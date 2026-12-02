// Package service is the host-independent facade for Mornstack's desktop UI.
package service

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/7innng/mornstack/internal/media"
	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/planner"
	"github.com/7innng/mornstack/internal/scheduler"
	"github.com/7innng/mornstack/internal/store"
)

type EventEmitter func(topic string, payload any)

const (
	PlanProgress   = "plan:progress"
	PlanCompleted  = "plan:completed"
	PlanUpdated    = "plan:updated"
	PlanFailed     = "plan:failed"
	LoginStatus    = "login:status"
	ProjectProfile = "project:profile"
	ProjectUpdated = "project:updated"
	TodoRouted     = "todo:routed"
	QueueUpdated   = "queue:updated"
)

type Planner interface {
	DetectCodex(context.Context, string) (model.Runtime, error)
	DetectMagpie(context.Context) (model.Gateway, error)
	Run(context.Context, model.Settings, planner.Request, planner.Report) (model.Plan, model.Usage, error)
	StartLogin(context.Context, model.Settings, func(model.LoginStatus)) (model.LoginStatus, error)
	TestConnection(context.Context, model.Settings, planner.Report) (model.Runtime, error)
}

type Options struct {
	DataDir           string
	DatabasePath      string
	DisableLocalAuth  bool
	Emit              EventEmitter
	Logger            *slog.Logger
	MagpieKey         func(context.Context) (string, error)
	Planner           Planner
	Now               func() time.Time
	RunTimeout        time.Duration
	SchedulerInterval time.Duration
	TodayDebounce     time.Duration
}

type Service struct {
	settingsMu        sync.Mutex
	checkID           string
	checkCancel       context.CancelFunc
	taskQACancel      context.CancelFunc
	dataDir           string
	store             *store.Store
	archive           *media.Archive
	planner           Planner
	emit              EventEmitter
	logger            *slog.Logger
	now               func() time.Time
	timeout           time.Duration
	ctx               context.Context
	cancel            context.CancelFunc
	lock              *os.File
	mu                sync.Mutex
	worker            sync.WaitGroup
	closeOnce         sync.Once
	closeErr          error
	closed            bool
	active            map[string]*job
	slot              chan struct{}
	wake              chan struct{}
	pending           []*job
	activeItem        *model.QueueItem
	urgentProfileID   string
	urgentPlanID      string
	backgroundCancel  context.CancelFunc
	routingActive     bool
	collectionPending bool
}

type job struct {
	originalQuestions []model.Question
	profileNotes      string
	run               model.PlanRun
	ctx               context.Context
	cancel            context.CancelFunc
	superseded        bool
	includeCarried    bool
}

func New(options Options) (*Service, error) {
	dataDir := options.DataDir
	if dataDir == "" && options.DatabasePath != "" {
		dataDir = filepath.Dir(options.DatabasePath)
	}
	if dataDir == "" {
		var err error
		dataDir, err = store.DefaultDir()
		if err != nil {
			return nil, err
		}
	}
	dataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return nil, err
	}
	dataDir, err = filepath.EvalSymlinks(dataDir)
	if err != nil {
		return nil, err
	}
	lock, err := lockDataDir(dataDir)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			lock.Close()
		}
	}()

	dbPath := options.DatabasePath
	if dbPath == "" {
		dbPath = filepath.Join(dataDir, "mornstack.db")
	}
	db, err := store.Open(dbPath, options.TodayDebounce)
	if err != nil {
		return nil, err
	}
	defer func() {
		if !ok {
			db.Close()
		}
	}()
	archive, err := media.Open(filepath.Join(dataDir, "images"))
	if err != nil {
		return nil, err
	}
	engine := options.Planner
	if engine == nil {
		engine, err = planner.New(planner.Options{
			CodexHome: filepath.Join(dataDir, "codex-home"), AllowLocalAuth: !options.DisableLocalAuth, MagpieKey: options.MagpieKey,
		})
		if err != nil {
			return nil, err
		}
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	timeout := options.RunTimeout
	if timeout <= 0 {
		timeout = 15 * time.Minute
	}
	interval := options.SchedulerInterval
	if interval <= 0 {
		interval = 15 * time.Second
	}

	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{
		store: db, dataDir: dataDir, archive: archive, planner: engine, emit: options.Emit, now: now, timeout: timeout,
		ctx: ctx, cancel: cancel, lock: lock, logger: options.Logger, active: make(map[string]*job), slot: make(chan struct{}, 1), wake: make(chan struct{}, 1),
	}
	if err := db.RecoverInterrupted(ctx, now()); err != nil {
		cancel()
		return nil, err
	}
	if err := db.RecoverBackground(ctx); err != nil {
		cancel()
		return nil, err
	}
	s.collect()
	s.worker.Add(2)
	go func() {
		defer s.worker.Done()
		s.work()
	}()
	go func() {
		defer s.worker.Done()
		scheduler.Run(ctx, interval, s.tick)
	}()
	ok = true
	return s, nil
}

func (s *Service) Close() error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.cancel()
		s.mu.Unlock()
		s.worker.Wait()
		s.closeErr = errors.Join(s.store.Close(), s.lock.Close())
	})
	return s.closeErr
}

func (s *Service) send(topic string, payload any) {
	if s.emit != nil {
		s.emit(topic, payload)
	}
}

// collect runs under the capture lock. An active run pins its snapshot until
// completion even if its source todo is edited or deleted.
func (s *Service) collect() {
	if len(s.active) != 0 || s.routingActive {
		s.collectionPending = true
		return
	}
	s.collectionPending = false
	images, err := s.store.Images(context.Background())
	if err == nil {
		referenced := make(map[string]bool, len(images))
		for id := range images {
			referenced[id] = true
		}
		err = s.archive.Collect(referenced)
	}
	if err != nil && s.logger != nil {
		s.logger.Warn("media cleanup", "category", model.Internal)
	}
}

func public(err error) error {
	if err != nil {
		return model.PublicError(err)
	}
	return nil
}
