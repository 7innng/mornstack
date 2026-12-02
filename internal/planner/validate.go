package planner

import (
	"container/heap"
	"io/fs"
	"regexp"
	"strings"

	"github.com/7innng/mornstack/internal/model"
)

var planID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)

func invalid(message string) error {
	return model.NewError(model.InvalidPlan, message)
}

// Validate sorts tasks and calculates blocked states. It never repairs invalid
// references or infers that an omitted input is unimportant.
func Validate(plan model.Plan, todos []model.TodoItem) (model.Plan, error) {
	return ValidateWithContext(plan, todos, nil)
}

// ValidateWithContext validates a generated plan against input todos and any
// carried-over tasks that may be referenced, updated, or replaced.
func ValidateWithContext(plan model.Plan, todos []model.TodoItem, carried []model.Task) (model.Plan, error) {
	return ValidateWithRequest(plan, todos, carried, nil)
}

// ValidateWithRequest validates a generated plan against input todos,
// carried-over tasks on the same date, and read-only cross-day unfinished tasks.
func ValidateWithRequest(plan model.Plan, todos []model.TodoItem, carried []model.Task, otherDateTasks []model.CrossDayTask) (model.Plan, error) {
	if strings.TrimSpace(plan.ProjectSummary) == "" || plan.Tasks == nil || plan.Questions == nil || plan.Dispositions == nil {
		return model.Plan{}, invalid("The project summary or a result collection is missing.")
	}
	inputs := make(map[string]map[string]bool, len(todos))
	for _, todo := range todos {
		images := make(map[string]bool, len(todo.Images))
		for _, image := range todo.Images {
			images[image.ID] = true
		}
		inputs[todo.ID] = images
	}
	carriedByID := make(map[string]model.Task, len(carried))
	carriedImages := make(map[string]map[string]bool, len(carried))
	for _, ct := range carried {
		carriedByID[ct.ID] = ct
		imgs := make(map[string]bool, len(ct.ImageIDs))
		for _, id := range ct.ImageIDs {
			imgs[id] = true
		}
		carriedImages[ct.ID] = imgs
	}

	tasks := make(map[string]int, len(plan.Tasks))
	questions := make(map[string]int, len(plan.Questions))
	replacedCarried := make(map[string]string)
	for i, task := range plan.Tasks {
		if !planID.MatchString(task.ID) || strings.TrimSpace(task.Title) == "" || strings.TrimSpace(task.Prompt) == "" ||
			task.ImageIDs == nil || task.DependencyIDs == nil || task.Evidence == nil {
			return model.Plan{}, invalid("A task is missing required fields.")
		}
		if _, duplicate := tasks[task.ID]; duplicate {
			return model.Plan{}, invalid("The plan contains duplicate task IDs.")
		}
		tasks[task.ID] = i
		if len(task.ReplacesCarriedIDs) > 0 {
			if err := checkRefs(task.ReplacesCarriedIDs, func(id string) bool {
				ct, ok := carriedByID[id]
				return ok && !ct.Done && replacedCarried[id] == ""
			}); err != nil {
				return model.Plan{}, invalid("A task replaces an unknown, completed, or already-replaced carried task.")
			}
			for _, cid := range task.ReplacesCarriedIDs {
				replacedCarried[cid] = task.ID
			}
		}
		if len(task.SourceIDs) == 0 {
			if len(task.ReplacesCarriedIDs) == 0 {
				return model.Plan{}, invalid("Every task and question must cite at least one todo.")
			}
		} else if err := checkRefs(task.SourceIDs, func(id string) bool { _, ok := inputs[id]; return ok }); err != nil {
			return model.Plan{}, err
		}
		if err := checkRefs(task.ImageIDs, func(id string) bool {
			for _, source := range task.SourceIDs {
				if inputs[source][id] {
					return true
				}
			}
			for _, cid := range task.ReplacesCarriedIDs {
				if carriedImages[cid][id] {
					return true
				}
			}
			return false
		}); err != nil {
			return model.Plan{}, invalid("A task refers to an image outside its sources.")
		}
		for _, evidence := range task.Evidence {
			if evidence.Line < 1 || evidence.Path == "." || !fs.ValidPath(evidence.Path) || strings.TrimSpace(evidence.Note) == "" {
				return model.Plan{}, invalid("Code evidence must use a relative project path, line, and note.")
			}
		}
	}

	keptCarried := make(map[string]model.Task, len(carried))
	for _, ct := range carried {
		if !ct.Done && replacedCarried[ct.ID] == "" {
			keptCarried[ct.ID] = ct
		}
	}

	otherDateByID := make(map[string]model.CrossDayTask, len(otherDateTasks))
	for _, od := range otherDateTasks {
		if od.TaskID != "" {
			otherDateByID[od.TaskID] = od
		}
	}

	seenUpdates := make(map[string]bool, len(plan.CarriedTaskUpdates))
	updateAddDeps := make(map[string][]string, len(plan.CarriedTaskUpdates))
	updateRemoveDeps := make(map[string]map[string]bool, len(plan.CarriedTaskUpdates))
	for _, u := range plan.CarriedTaskUpdates {
		if _, ok := keptCarried[u.ID]; !ok || seenUpdates[u.ID] {
			return model.Plan{}, invalid("A carried task update targets an unknown, completed, replaced, or duplicate task.")
		}
		seenUpdates[u.ID] = true
		if err := checkRefs(u.AddDependencyIDs, func(id string) bool {
			if id == u.ID {
				return false
			}
			if _, ok := tasks[id]; ok {
				return true
			}
			_, ok := keptCarried[id]
			return ok
		}); err != nil {
			return model.Plan{}, invalid("A carried task update refers to an unknown dependency.")
		}
		if len(u.RemoveDependencyIDs) > 0 {
			if err := checkRefs(u.RemoveDependencyIDs, func(id string) bool {
				return id != "" && id != u.ID
			}); err != nil {
				return model.Plan{}, invalid("A carried task update contains an invalid dependency removal.")
			}
			rm := make(map[string]bool, len(u.RemoveDependencyIDs))
			for _, dep := range u.RemoveDependencyIDs {
				rm[dep] = true
			}
			updateRemoveDeps[u.ID] = rm
		}
		updateAddDeps[u.ID] = u.AddDependencyIDs
	}

	for i := range plan.Tasks {
		if len(plan.Tasks[i].RelatedTasks) == 0 {
			plan.Tasks[i].RelatedTasks = nil
			continue
		}
		cleaned := make([]model.RelatedTaskRef, 0, min(len(plan.Tasks[i].RelatedTasks), 4))
		seenRef := make(map[string]bool, len(plan.Tasks[i].RelatedTasks))
		for _, ref := range plan.Tasks[i].RelatedTasks {
			tid := strings.TrimSpace(ref.TaskID)
			reason := truncateUTF8(strings.TrimSpace(ref.Reason), 160)
			if tid == "" || reason == "" || seenRef[tid] {
				continue
			}
			od, ok := otherDateByID[tid]
			if !ok {
				continue
			}
			seenRef[tid] = true
			cleaned = append(cleaned, model.RelatedTaskRef{
				TaskID:     od.TaskID,
				Number:     od.Number,
				TargetDate: od.TargetDate,
				Title:      od.Title,
				Reason:     reason,
			})
			if len(cleaned) == 4 {
				break
			}
		}
		plan.Tasks[i].RelatedTasks = cleaned
	}

	blocked := make([]bool, len(plan.Tasks))
	for i, question := range plan.Questions {
		if !planID.MatchString(question.ID) || strings.TrimSpace(question.Question) == "" || question.BlockedTaskIDs == nil {
			return model.Plan{}, invalid("A clarification question is missing required fields.")
		}
		if _, duplicate := questions[question.ID]; duplicate {
			return model.Plan{}, invalid("The plan contains duplicate question IDs.")
		}
		questions[question.ID] = i
		if err := checkRefs(question.BlockedTaskIDs, func(id string) bool { _, ok := tasks[id]; return ok }); err != nil {
			return model.Plan{}, invalid("A question refers to an unknown or duplicate blocked task.")
		}
		blocksCarriedRefresh := false
		for _, id := range question.BlockedTaskIDs {
			idx := tasks[id]
			blocked[idx] = true
			if len(plan.Tasks[idx].ReplacesCarriedIDs) > 0 {
				blocksCarriedRefresh = true
			}
		}
		if len(question.SourceIDs) == 0 {
			if !blocksCarriedRefresh {
				return model.Plan{}, invalid("Every task and question must cite at least one todo.")
			}
		} else if err := checkRefs(question.SourceIDs, func(id string) bool { _, ok := inputs[id]; return ok }); err != nil {
			return model.Plan{}, err
		}
		plan.Questions[i].Basis = strings.TrimSpace(question.Basis)
		if len(question.Options) > 0 {
			cleaned := make([]string, 0, min(len(question.Options), 4))
			seenOpt := make(map[string]bool, len(question.Options))
			for _, raw := range question.Options {
				opt := strings.TrimSpace(raw)
				if opt == "" {
					continue
				}
				key := strings.ToLower(opt)
				if key == "其他" || key == "other" || seenOpt[key] {
					continue
				}
				seenOpt[key] = true
				cleaned = append(cleaned, opt)
				if len(cleaned) == 4 {
					break
				}
			}
			plan.Questions[i].Options = cleaned
		}
	}
	if err := validateDispositions(plan, inputs, tasks, questions); err != nil {
		return model.Plan{}, err
	}

	ordered, err := sortTasks(plan.Tasks, tasks, blocked, keptCarried, replacedCarried, updateAddDeps, updateRemoveDeps)
	if err != nil {
		return model.Plan{}, err
	}
	plan.Tasks = ordered
	plan.UpdatedProjectNotes = strings.TrimSpace(plan.UpdatedProjectNotes)
	plan.ProfileUpdates = cleanProfileLearning(plan.ProfileUpdates)
	return plan, nil
}

// ValidateRefreshScope checks the user's replacement intent, not just the
// internal consistency of the graph returned by the model.
func ValidateRefreshScope(plan model.Plan, req Request) error {
	if !req.IncludeCarried && len(req.TargetTaskIDs) == 0 {
		return nil
	}
	required := map[string]bool{}
	allowed := map[string]bool{}
	if req.IncludeCarried {
		for _, task := range req.CarriedTasks {
			required[task.ID] = true
			allowed[task.ID] = true
		}
	} else {
		for _, id := range req.TargetTaskIDs {
			required[id] = true
			allowed[id] = true
		}
		for _, id := range req.RelatedTaskIDs {
			allowed[id] = true
		}
		for _, id := range req.ImplicitRelatedTaskIDs {
			allowed[id] = true
		}
	}
	for _, t := range plan.Tasks {
		for _, id := range t.ReplacesCarriedIDs {
			if !allowed[id] {
				return invalid("生成结果试图替换无关任务。")
			}
			delete(required, id)
		}
	}
	for _, update := range plan.CarriedTaskUpdates {
		if !allowed[update.ID] {
			return invalid("生成结果试图调整无关任务的依赖。")
		}
	}
	if len(required) > 0 {
		return invalid("生成结果未覆盖选定的任务。")
	}
	return nil
}

func cleanProfileLearning(raw *model.ProfileLearning) *model.ProfileLearning {
	if raw == nil {
		return nil
	}
	out := &model.ProfileLearning{}
	seenMod := make(map[string]bool)
	for _, m := range raw.Modules {
		name := truncateUTF8(strings.TrimSpace(m.Name), 120)
		area := truncateUTF8(strings.TrimSpace(m.Area), 160)
		if name == "" || area == "" {
			continue
		}
		key := strings.ToLower(name + "|" + area)
		if seenMod[key] {
			continue
		}
		seenMod[key] = true
		kws := make([]string, 0, min(len(m.Keywords), 8))
		seenKW := make(map[string]bool)
		for _, rawKW := range m.Keywords {
			kw := truncateUTF8(strings.TrimSpace(rawKW), 96)
			if kw == "" {
				continue
			}
			lk := strings.ToLower(kw)
			if seenKW[lk] {
				continue
			}
			seenKW[lk] = true
			kws = append(kws, kw)
			if len(kws) == 8 {
				break
			}
		}
		out.Modules = append(out.Modules, model.ProfileModule{Name: name, Area: area, Keywords: kws})
		if len(out.Modules) == 6 {
			break
		}
	}
	seenUI := make(map[string]bool)
	for _, rawUI := range raw.UIKeywords {
		kw := truncateUTF8(strings.TrimSpace(rawUI), 120)
		if kw == "" {
			continue
		}
		lk := strings.ToLower(kw)
		if seenUI[lk] {
			continue
		}
		seenUI[lk] = true
		out.UIKeywords = append(out.UIKeywords, kw)
		if len(out.UIKeywords) == 16 {
			break
		}
	}
	seenFact := make(map[string]bool)
	for _, rawFact := range raw.Knowledge {
		fact := truncateUTF8(strings.TrimSpace(rawFact), 240)
		if fact == "" {
			continue
		}
		lk := strings.ToLower(fact)
		if seenFact[lk] {
			continue
		}
		seenFact[lk] = true
		out.Knowledge = append(out.Knowledge, fact)
		if len(out.Knowledge) == 6 {
			break
		}
	}
	if len(out.Modules) == 0 && len(out.UIKeywords) == 0 && len(out.Knowledge) == 0 {
		return nil
	}
	return out
}

func knownSources(ids []string, inputs map[string]map[string]bool) error {
	if len(ids) == 0 {
		return invalid("Every task and question must cite at least one todo.")
	}
	return checkRefs(ids, func(id string) bool { _, ok := inputs[id]; return ok })
}

func checkRefs(ids []string, contains func(string) bool) error {
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] || !contains(id) {
			return invalid("The plan contains an unknown or duplicate reference.")
		}
		seen[id] = true
	}
	return nil
}

func validateDispositions(plan model.Plan, inputs map[string]map[string]bool, tasks, questions map[string]int) error {
	type links struct{ tasks, questions map[string]bool }
	expected := make(map[string]links, len(inputs))
	for id := range inputs {
		expected[id] = links{tasks: make(map[string]bool), questions: make(map[string]bool)}
	}
	for _, task := range plan.Tasks {
		for _, id := range task.SourceIDs {
			expected[id].tasks[task.ID] = true
		}
	}
	for _, question := range plan.Questions {
		for _, id := range question.SourceIDs {
			expected[id].questions[question.ID] = true
		}
	}
	for _, disposition := range plan.Dispositions {
		link, exists := expected[disposition.TodoID]
		if !exists || disposition.TaskIDs == nil || disposition.QuestionIDs == nil ||
			len(disposition.TaskIDs)+len(disposition.QuestionIDs) == 0 {
			return invalid("Every todo must have one disposition that links it to work or a question.")
		}
		if len(disposition.TaskIDs) != len(link.tasks) || len(disposition.QuestionIDs) != len(link.questions) {
			return invalid("The dispositions do not match the cited sources.")
		}
		if err := checkRefs(disposition.TaskIDs, func(id string) bool { _, ok := tasks[id]; return ok && link.tasks[id] }); err != nil {
			return err
		}
		if err := checkRefs(disposition.QuestionIDs, func(id string) bool { _, ok := questions[id]; return ok && link.questions[id] }); err != nil {
			return err
		}
		delete(expected, disposition.TodoID)
	}
	if len(expected) != 0 {
		return invalid("The plan does not cover every input todo.")
	}
	return nil
}

func sortTasks(
	tasks []model.Task,
	indexes map[string]int,
	blocked []bool,
	keptCarried map[string]model.Task,
	replacedCarried map[string]string,
	updateAddDeps map[string][]string,
	updateRemoveDeps map[string]map[string]bool,
) ([]model.Task, error) {
	// Validate new task dependencies (may reference new tasks or kept carried tasks)
	// and check acyclicity across the combined [newTasks + keptCarried] graph.
	type node struct {
		isNew  bool
		newIdx int
		id     string
		deps   []string
		blked  bool
	}
	nodes := make([]node, 0, len(tasks)+len(keptCarried))
	nodeIdx := make(map[string]int, len(tasks)+len(keptCarried))
	for i, task := range tasks {
		if err := checkRefs(task.DependencyIDs, func(id string) bool {
			if id == task.ID {
				return false
			}
			if _, ok := indexes[id]; ok {
				return true
			}
			_, ok := keptCarried[id]
			return ok
		}); err != nil {
			return nil, err
		}
		nodeIdx[task.ID] = len(nodes)
		nodes = append(nodes, node{isNew: true, newIdx: i, id: task.ID, deps: task.DependencyIDs, blked: blocked[i]})
	}
	for id, ct := range keptCarried {
		seen := make(map[string]bool)
		rm := updateRemoveDeps[id]
		deps := make([]string, 0, len(ct.DependencyIDs)+len(updateAddDeps[id]))
		for _, dep := range ct.DependencyIDs {
			if rm[dep] {
				continue
			}
			if repl, ok := replacedCarried[dep]; ok {
				if rm[repl] {
					continue
				}
				dep = repl
			}
			if dep != id && !seen[dep] {
				if _, okNew := indexes[dep]; okNew {
					seen[dep] = true
					deps = append(deps, dep)
				} else if _, okKept := keptCarried[dep]; okKept {
					seen[dep] = true
					deps = append(deps, dep)
				}
			}
		}
		for _, dep := range updateAddDeps[id] {
			if dep != id && !seen[dep] {
				seen[dep] = true
				deps = append(deps, dep)
			}
		}
		nodeIdx[id] = len(nodes)
		nodes = append(nodes, node{isNew: false, id: id, deps: deps, blked: ct.Blocked})
	}

	indegree := make([]int, len(nodes))
	dependents := make([][]int, len(nodes))
	queue := &indexHeap{}
	for i, n := range nodes {
		indegree[i] = len(n.deps)
		if indegree[i] == 0 {
			heap.Push(queue, i)
		}
		for _, dep := range n.deps {
			dIdx := nodeIdx[dep]
			dependents[dIdx] = append(dependents[dIdx], i)
		}
	}

	visited := 0
	result := make([]model.Task, 0, len(tasks))
	for queue.Len() > 0 {
		i := heap.Pop(queue).(int)
		visited++
		n := nodes[i]
		if n.isNew {
			task := tasks[n.newIdx]
			task.Blocked, task.Done = n.blked, false
			result = append(result, task)
		}
		for _, child := range dependents[i] {
			if n.blked {
				nodes[child].blked = true
			}
			indegree[child]--
			if indegree[child] == 0 {
				heap.Push(queue, child)
			}
		}
	}
	if visited != len(nodes) {
		return nil, invalid("The task dependencies contain a cycle.")
	}
	return result, nil
}

type indexHeap []int

func (h indexHeap) Len() int           { return len(h) }
func (h indexHeap) Less(i, j int) bool { return h[i] < h[j] }
func (h indexHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *indexHeap) Push(n any)        { *h = append(*h, n.(int)) }
func (h *indexHeap) Pop() any {
	values := *h
	n := values[len(values)-1]
	*h = values[:len(values)-1]
	return n
}

// ScopeIDs makes model-local identifiers unique across runs while preserving
// references to already-scoped carried task IDs.
func ScopeIDs(plan *model.Plan, runID string) {
	scope := func(id string) string { return runID + ":" + id }
	localTasks := make(map[string]bool, len(plan.Tasks))
	for _, task := range plan.Tasks {
		localTasks[task.ID] = true
	}
	scopeTaskRefs := func(ids []string) {
		for i, id := range ids {
			if localTasks[id] {
				ids[i] = scope(id)
			}
		}
	}
	scopeAll := func(ids []string) {
		for i, id := range ids {
			ids[i] = scope(id)
		}
	}
	for i := range plan.Tasks {
		task := &plan.Tasks[i]
		task.ID = scope(task.ID)
		scopeTaskRefs(task.DependencyIDs)
	}
	for i := range plan.Questions {
		question := &plan.Questions[i]
		question.ID = scope(question.ID)
		scopeTaskRefs(question.BlockedTaskIDs)
	}
	for i := range plan.Dispositions {
		scopeTaskRefs(plan.Dispositions[i].TaskIDs)
		scopeAll(plan.Dispositions[i].QuestionIDs)
	}
	for i := range plan.CarriedTaskUpdates {
		scopeTaskRefs(plan.CarriedTaskUpdates[i].AddDependencyIDs)
	}
}
