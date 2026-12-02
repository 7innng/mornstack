import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Check, Copy, ExternalLink, RefreshCw, Trash2 } from 'lucide-react';
import { api } from '../lib/api';
import { copyText } from '../lib/clipboard';
import { parseBackendError } from '../lib/errors';
import { clearThumbnailCache } from '../lib/images';
import type {
  AuthStatus,
  ConnectionMode,
  ControlStatus,
  GatewayInfo,
  LoginStatus,
  ModelOption,
  RuntimeInfo,
  ProxyMode,
  SettingsInput,
  Settings,
  StorageStats,
} from '../types';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from './ui/alert-dialog';
import { Button } from './ui/button';
import { Checkbox } from './ui/checkbox';
import { Dialog, DialogBody, DialogContent, DialogFooter, DialogHeader, DialogTitle } from './ui/dialog';
import { Input } from './ui/input';
import { Segmented } from './ui/segmented';
import { Spinner } from './ui/spinner';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './ui/select';
import { Switch } from './ui/switch';

interface Props {
  open: boolean;
  settings: Settings | null;
  loginStatus: LoginStatus | null;
  onClose: () => void;
  onSaved: (next: Settings) => void;
  onHistoryCleaned?: () => void;
  onToast: (message: string) => void;
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

const DEFAULT_MODEL_SENTINEL = '__codex_default__';
const CUSTOM_MODEL_SENTINEL = '__codex_custom__';
const HOURS = Array.from({ length: 24 }, (_, i) => String(i).padStart(2, '0'));
const BASE_MINUTES = ['00', '15', '30', '45'];

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="space-y-2">
      <h3 className="px-1 text-meta font-medium text-zinc-400">{title}</h3>
      <div className="divide-y divide-zinc-100 rounded-xl border border-hairline bg-white">{children}</div>
    </section>
  );
}

function Row({
  label,
  hint,
  children,
}: {
  label: ReactNode;
  hint?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <div className="flex min-h-12 items-center justify-between gap-4 px-4 py-2.5">
      <div className="min-w-0">
        <div className="text-body font-medium text-ink">{label}</div>
        {hint && <p className="truncate text-meta text-zinc-400">{hint}</p>}
      </div>
      {children !== undefined && <div className="flex min-w-0 shrink-0 items-center gap-2">{children}</div>}
    </div>
  );
}

function Dot({ tone }: { tone: 'ok' | 'error' | 'idle' | 'busy' }) {
  const cls =
    tone === 'ok'
      ? 'bg-ink'
      : tone === 'error'
        ? 'bg-signal'
        : tone === 'busy'
          ? 'animate-pulse bg-zinc-400'
          : 'bg-zinc-300';
  return <span className={`size-1.5 shrink-0 rounded-full ${cls}`} />;
}

function splitClock(clock: string): [string, string] {
  const match = /^(\d{2}):(\d{2})$/.exec(clock.trim());
  if (!match) return ['23', '00'];
  return [match[1], match[2]];
}

export function SettingsModal({ open, settings, loginStatus, onClose, onSaved, onHistoryCleaned, onToast }: Props) {
  const [codexPath, setCodexPath] = useState('');
  const [connectionMode, setConnectionMode] = useState<ConnectionMode>('direct');
  const [modelFilter, setModelFilter] = useState('');
  const [modelName, setModelName] = useState('');
  const [baseUrl, setBaseUrl] = useState('');
  const [removeApiKey, setRemoveApiKey] = useState(false);
  const [apiKey, setApiKey] = useState('');
  const [contextWindow, setContextWindow] = useState('');
  const [proxyMode, setProxyMode] = useState<ProxyMode>('auto');
  const [detectedProxy, setDetectedProxy] = useState<string | null>(null);
  const [proxyUrl, setProxyUrl] = useState('');
  const serial = useRef(0);
  const checkId = useRef<string | null>(null);
  const dialogVersion = useRef(0);
  const [customModel, setCustomModel] = useState(false);
  const [consentGranted, setConsentGranted] = useState(false);
  const [confirmTransfer, setConfirmTransfer] = useState(false);
  const [nightlyEnabled, setNightlyEnabled] = useState(false);
  const [nightlyTime, setNightlyTime] = useState('23:00');
  const [autoRouteEnabled, setAutoRouteEnabled] = useState(true);
  const [autoPlanTodayEnabled, setAutoPlanTodayEnabled] = useState(false);

  const [retentionDays, setRetentionDays] = useState(30);
  const [storageStats, setStorageStats] = useState<StorageStats | null>(null);
  const [cleaningHistory, setCleaningHistory] = useState(false);
  const [confirmCleanupOpen, setConfirmCleanupOpen] = useState(false);
  const [controlStatus, setControlStatus] = useState<ControlStatus | null>(null);
  const [installingSkill, setInstallingSkill] = useState<string | null>(null);
  const [installedSkills, setInstalledSkills] = useState<Record<string, string>>({});
  const [copyingSkillPrompt, setCopyingSkillPrompt] = useState(false);
  const [copiedSkillPrompt, setCopiedSkillPrompt] = useState(false);

  const [runtime, setRuntime] = useState<RuntimeInfo | null>(null);

  const [authStatus, setAuthStatus] = useState<AuthStatus | null>(null);
  const [checkingAuth, setCheckingAuth] = useState(false);

  const [directModels, setDirectModels] = useState<ModelOption[]>([]);
  const [loadingModels, setLoadingModels] = useState(false);
  const [modelsErr, setModelsErr] = useState<string | null>(null);

  const [gateway, setGateway] = useState<GatewayInfo | null>(null);
  const [gatewayErr, setGatewayErr] = useState<string | null>(null);
  const [detectingMagpie, setDetectingMagpie] = useState(false);

  const [loggingIn, setLoggingIn] = useState(false);
  const [testingConn, setTestingConn] = useState(false);
  const [testResult, setTestResult] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!open || !settings) {
      setApiKey('');
      return;
    }
    setRemoveApiKey(false);
    setApiKey('');
    setBaseUrl(settings.baseUrl || '');
    setContextWindow(settings.contextWindow ? String(settings.contextWindow) : '');
    setProxyMode(settings.proxyMode || 'auto');
    setProxyUrl(settings.proxyUrl || '');
    setGateway(null);
    setGatewayErr(null);
    setStorageStats(null);
    setCodexPath(settings.codexPath);
    setConnectionMode(settings.connectionMode);
    setModelName(settings.model);
    setCustomModel(false);
    setModelFilter('');
    setConsentGranted(settings.consentGranted);
    setConfirmTransfer(false);
    setNightlyEnabled(settings.nightlyEnabled);
    setNightlyTime(settings.nightlyTime || '23:00');
    setAutoRouteEnabled(settings.autoRouteEnabled ?? true);
    setAutoPlanTodayEnabled(settings.autoPlanTodayEnabled ?? false);
    setError(null);
    setTestResult(null);
    setCopiedSkillPrompt(false);
    if (typeof api.getControlStatus === 'function') {
      void api.getControlStatus().then(setControlStatus).catch(() => setControlStatus(null));
    }
  }, [open, settings]);

  const handleInstallSkill = async (target: 'claude' | 'codex' | 'antigravity', label: string) => {
    if (installingSkill) return;
    setInstallingSkill(target);
    setError(null);
    try {
      const res = await api.installAISkill(target);
      setInstalledSkills((prev) => ({ ...prev, [target]: res.path }));
      onToast(`已为 ${label} 安装 Mornstack Skill`);
    } catch (err) {
      setError(parseBackendError(err).message);
    } finally {
      setInstallingSkill(null);
    }
  };

  const handleCopySkillInstallPrompt = async () => {
    if (copyingSkillPrompt) return;
    setCopyingSkillPrompt(true);
    setError(null);
    try {
      const prompt = await api.getAISkillInstallPrompt();
      await copyText(prompt);
      setCopiedSkillPrompt(true);
      onToast('已复制通用安装提示词，直接发给 Cursor / Windsurf / Cline 等 AI 即可安装');
      window.setTimeout(() => setCopiedSkillPrompt(false), 2500);
    } catch (err) {
      setError(parseBackendError(err).message);
    } finally {
      setCopyingSkillPrompt(false);
    }
  };

  const stopCheck = () => {
    const id = checkId.current;
    checkId.current = null;
    if (id) void api.cancelConnectionCheck(id).catch(() => {});
    setTestingConn(false);
  };
  useEffect(() => {
    setTestResult(null);
    setError(null);
    return stopCheck;
  }, [open, connectionMode, modelName, codexPath, apiKey, removeApiKey, baseUrl, contextWindow, proxyMode, proxyUrl]);

  useEffect(() => {
    dialogVersion.current++;
    setDetectingMagpie(false);
    setCheckingAuth(false);
    setLoadingModels(false);
    return () => { dialogVersion.current++; };
  }, [open, connectionMode]);

  useEffect(() => {
    if (!open || connectionMode === 'magpie' || proxyMode !== 'auto') return;
    let current = true;
    setDetectedProxy(null);
    void api.detectLocalProxy().then((value) => {
      if (current) setDetectedProxy(value);
    }).catch(() => { if (current) setDetectedProxy(''); });
    return () => { current = false; };
  }, [open, connectionMode, proxyMode]);

  const refreshStorageStats = async (days: number) => {
    try {
      setStorageStats(await api.getStorageStats(days));
    } catch {
      // Non-critical diagnostic display.
    }
  };

  const handleCleanupHistory = async () => {
    setConfirmCleanupOpen(false);
    setCleaningHistory(true);
    setError(null);
    try {
      const res = await api.cleanupHistory(retentionDays);
      clearThumbnailCache();
      await refreshStorageStats(retentionDays);
      onHistoryCleaned?.();
      const totalItems = res.deletedTodos + res.deletedPlans + res.deletedRuns;
      onToast(
        totalItems > 0
          ? `已清理 ${totalItems} 条历史记录${res.reclaimedBytes > 0 ? `，释放 ${formatBytes(res.reclaimedBytes)}` : ''}`
          : '没有可清理的历史记录',
      );
    } catch (err) {
      setError(parseBackendError(err).message);
    } finally {
      setCleaningHistory(false);
    }
  };

  const viaAPI = connectionMode === 'api';
  const providerEndpoint = viaAPI || connectionMode === 'custom';
  const needsReconsent =
    !settings?.consentGranted || settings.connectionMode !== connectionMode ||
    (providerEndpoint && settings.baseUrl !== baseUrl.trim().replace(/\/+$/, ''));

  const runRefreshDirectState = async () => {
    const version = dialogVersion.current;
    setCheckingAuth(true);
    setLoadingModels(true);
    setModelsErr(null);
    try {
      const auth = await api.getCodexAuthStatus();
      if (dialogVersion.current !== version) return;
      setAuthStatus(auth);
      setCheckingAuth(false);
      const models = await api.listDirectModels();
      if (dialogVersion.current === version) setDirectModels(models);
    } catch (err) {
      if (dialogVersion.current === version) setModelsErr(parseBackendError(err).message);
    } finally {
      if (dialogVersion.current === version) {
        setCheckingAuth(false);
        setLoadingModels(false);
      }
    }
  };

  const runDetectMagpie = async (preferredModel?: string) => {
    const version = dialogVersion.current;
    setDetectingMagpie(true);
    setGatewayErr(null);
    try {
      const info = await api.detectMagpie();
      if (dialogVersion.current !== version) return;
      setGateway(info);
      if (info.models.length > 0) {
        setModelName((current) => {
          const active = current.trim() || preferredModel?.trim() || '';
          if (active) {
            return active;
          }
          return info.models[0];
        });
      }
    } catch (err) {
      if (dialogVersion.current !== version) return;
      setGateway(null);
      setGatewayErr(parseBackendError(err).message);
    } finally {
      if (dialogVersion.current === version) setDetectingMagpie(false);
    }
  };

  const handlePickBinary = async () => {
    try {
      const chosen = await api.pickCodexExecutable();
      if (chosen) setCodexPath(chosen);
    } catch (err) {
      setError(parseBackendError(err).message);
    }
  };

  const handleLogin = async () => {
    setLoggingIn(true);
    setError(null);
    try {
      await api.startCodexLogin();
      await runRefreshDirectState();
      onToast('已登录');
    } catch (err) {
      setError(parseBackendError(err).message);
    } finally {
      setLoggingIn(false);
    }
  };

  const draftSettings = (): SettingsInput => ({
    baseUrl: baseUrl.trim(),
    removeApiKey: providerEndpoint && removeApiKey,
    apiKey: providerEndpoint ? apiKey.trim() : '',
    hasApiKey: Boolean(settings?.hasApiKey && settings.baseUrl === baseUrl.trim()),
    proxyMode,
    proxyUrl,
    contextWindow: Number(contextWindow) || 0,
    codexPath: codexPath.trim(),
    connectionMode,
    model: modelName.trim(),
    consentGranted,
    nightlyEnabled,
    nightlyTime: nightlyTime.trim() || '23:00',
    autoRouteEnabled,
    autoPlanTodayEnabled,
    confirmDataTransfer: confirmTransfer || (consentGranted && !needsReconsent),
  });

  const handleSave = async (): Promise<Settings | null> => {
    setSaving(true);
    setError(null);
    try {
      const saved = await api.updateSettings(draftSettings());
      onSaved(saved);
      setConfirmTransfer(false);
      return saved;
    } catch (err) {
      setError(parseBackendError(err).message);
      return null;
    } finally {
      setSaving(false);
    }
  };

  const handleTestConnection = async () => {
    setTestResult(null);
    setError(null);
    if (checkId.current) return;
    const id = String(++serial.current);
    checkId.current = id;
    setTestingConn(true);
    try {
      const rt = await api.checkConnection(id, draftSettings());
      if (checkId.current !== id) return;
      setRuntime(rt);
      setTestResult(viaAPI ? '工具调用与输出通过' : '模型已响应');
    } catch (err) {
      if (checkId.current === id) setError(parseBackendError(err).message);
    } finally {
      if (checkId.current === id) {
        checkId.current = null;
        setTestingConn(false);
      }
    }
  };

  const handleModeSwitch = (mode: ConnectionMode) => {
    setConnectionMode(mode);
    const sameProviderForm = providerEndpoint && (mode === 'custom' || mode === 'api');
    if (!sameProviderForm) {
      setModelName(mode === settings?.connectionMode ? settings.model : '');
      setApiKey('');
      setRemoveApiKey(false);
    }
    setCustomModel(false);
    setModelFilter('');
    setConfirmTransfer(false);
  };

  const catalog = connectionMode === 'magpie' ? gateway?.models ?? [] : directModels.map((m) => m.id);
  const filterModels = catalog.length > 60 && !providerEndpoint;
  const visible = filterModels ? new Set(catalog.filter((id) => id.toLowerCase().includes(modelFilter.toLowerCase().trim())).slice(0, 60)) : null;
  if (visible && modelName) visible.add(modelName);

  const defaultDirectModel = directModels.find((m) => m.isDefault) ?? directModels[0];
  const isSignedIn = Boolean(authStatus?.signedIn || loginStatus?.state === 'signedIn');

  const isCustomModel =
    customModel || (directModels.length > 0 && modelName !== '' && !directModels.some((m) => m.id === modelName));
  const directSelectValue = isCustomModel
    ? CUSTOM_MODEL_SENTINEL
    : modelName === ''
      ? DEFAULT_MODEL_SENTINEL
      : modelName;

  const [hour, minute] = splitClock(nightlyTime);
  const minuteOptions = BASE_MINUTES.includes(minute)
    ? BASE_MINUTES
    : [...BASE_MINUTES, minute].sort();


  const modelBusy = loadingModels || checkingAuth;
  const errCard =
    'rounded-xl border border-hairline bg-canvas px-3.5 py-2.5 text-ui text-zinc-700';

  return (
    <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
      <DialogContent className="max-w-[560px]">
        <DialogHeader>
          <DialogTitle>设置</DialogTitle>
        </DialogHeader>

        <DialogBody className="space-y-5">
          <Section title="连接">
            <Row label="方式">
              <Segmented
                size="sm"
                value={connectionMode}
                onValueChange={handleModeSwitch}
                options={[
                  { value: 'direct', label: 'Codex 直连' },
                  { value: 'magpie', label: 'Magpie' },
                  { value: 'api', label: 'API 直连' },
                  { value: 'custom', label: 'API + Codex' },
                ]}
              />
            </Row>

            {filterModels && <Row label="筛选模型" hint={`共 ${catalog.length} 个，每次显示最多 60 个匹配项`}>
              <Input aria-label="筛选模型" value={modelFilter} onChange={(e) => setModelFilter(e.target.value)} placeholder="输入模型名" className="w-[230px]" />
            </Row>}
            <div key={connectionMode} className="divide-y divide-zinc-100 animate-text-blur">
            {providerEndpoint ? (
              <>
                <Row label="Base URL" hint={viaAPI ? '无需安装 Codex · Responses' : '使用兼容 Responses 的服务地址'}>
                  <Input aria-label="Base URL" value={baseUrl} onChange={(e) => {
                    setBaseUrl(e.target.value);
                    setApiKey('');
                    setRemoveApiKey(false);
                    setConfirmTransfer(false);
                  }} placeholder="https://…/v1" spellCheck={false} className="w-[230px] font-mono text-meta" />
                </Row>
                <Row
                  label="API Key"
                  hint={
                    removeApiKey
                      ? '保存后从本机凭据移除'
                      : typeof navigator !== 'undefined' && /mac/i.test(navigator.platform || navigator.userAgent)
                        ? '仅保存在本机钥匙串'
                        : '仅保存在 Windows 凭据管理器'
                  }
                >
                  <Input aria-label="API Key" type="password" autoComplete="new-password" value={apiKey}
                    onChange={(e) => { setApiKey(e.target.value); setRemoveApiKey(false); }}
                    placeholder={!removeApiKey && settings?.hasApiKey && settings.baseUrl === baseUrl ? '已保存，输入可替换' : '无鉴权服务可留空'}
                    className="w-[180px]" />
                  {settings?.hasApiKey && settings.baseUrl === baseUrl && <Button size="sm" variant="ghost"
                    onClick={() => { setApiKey(''); setRemoveApiKey(!removeApiKey); }}>{removeApiKey ? '撤销' : '移除'}</Button>}
                </Row>
                <Row label="模型 ID">
                  <Input aria-label="模型 ID" value={modelName} onChange={(e) => setModelName(e.target.value)} placeholder="填写服务商的模型名" spellCheck={false} className="w-[230px] font-mono text-meta" />
                </Row>
                {!viaAPI && <Row label="上下文窗口" hint="单位 token；留空由 Codex 决定">
                  <Input aria-label="上下文窗口" value={contextWindow} inputMode="numeric" pattern="[0-9]*" onChange={(e) => { if (/^\d{0,9}$/.test(e.target.value)) setContextWindow(e.target.value); }} placeholder="模型默认" className="w-[130px]" />
                </Row>}
              </>
            ) : connectionMode === 'direct' ? (
              <>
                <Row label="账号">
                  <span className="inline-flex items-center gap-2 text-ui text-zinc-500">
                    <Dot tone={checkingAuth ? 'busy' : isSignedIn ? 'ok' : 'idle'} />
                    <span key={checkingAuth ? 'checking' : isSignedIn ? 'in' : 'out'} className="inline-block animate-text-blur">
                      {checkingAuth ? '检测中' : isSignedIn ? '已登录' : authStatus ? '未登录' : '待检测'}
                    </span>
                  </span>
                  {!isSignedIn && authStatus && (
                    <Button size="sm" variant="primary" disabled={loggingIn} onClick={() => void handleLogin()}>
                      {loggingIn && <Spinner />}
                      {loggingIn ? '登录中' : '登录'}
                    </Button>
                  )}
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      disabled={modelBusy}
                      onClick={() => void runRefreshDirectState()}
                      title="检测账号与模型"
                      aria-label="检测账号与模型"
                    >
                      <RefreshCw className={modelBusy ? 'animate-spin' : ''} />
                    </Button>
                </Row>

                {loginStatus && loginStatus.state !== 'signedIn' && (
                  <Row
                    label={
                      <span className="text-ui font-normal text-zinc-600">
                        {loginStatus.state === 'waitingForBrowser'
                          ? '等待浏览器授权'
                          : loginStatus.state === 'starting'
                            ? '启动授权…'
                            : loginStatus.error?.message || '登录失败'}
                      </span>
                    }
                  >
                    {loginStatus.url && (
                      <Button
                        size="sm"
                        variant="secondary"
                        onClick={() => void api.openExternalURL(loginStatus.url!)}
                      >
                        打开
                        <ExternalLink />
                      </Button>
                    )}
                  </Row>
                )}

                <Row
                  label="模型"
                  hint={directModels.length === 0 ? (loadingModels ? '加载中…' : modelsErr || '暂无模型') : undefined}
                >
                  {directModels.length > 0 && (
                    <Select
                      value={directSelectValue}
                      onValueChange={(val) => {
                        setCustomModel(val === CUSTOM_MODEL_SENTINEL);
                        if (val === DEFAULT_MODEL_SENTINEL) {
                          setModelName('');
                        } else if (val !== CUSTOM_MODEL_SENTINEL) {
                          setModelName(val);
                        }
                      }}
                    >
                      <SelectTrigger className="w-[240px]">
                        <SelectValue placeholder="选择模型" />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value={DEFAULT_MODEL_SENTINEL}>
                          默认{defaultDirectModel ? `（${defaultDirectModel.displayName}）` : ''}
                        </SelectItem>
                        {directModels.filter((m) => !visible || visible.has(m.id)).map((m) => (
                          <SelectItem key={m.id} value={m.id} title={m.id}>
                            {m.displayName}
                          </SelectItem>
                        ))}
                        <SelectItem value={CUSTOM_MODEL_SENTINEL}>自定义</SelectItem>
                      </SelectContent>
                    </Select>
                  )}
                </Row>

                {(isCustomModel || directModels.length === 0) && (
                  <Row label="模型 ID">
                    <Input
                      value={modelName}
                      onChange={(e) => setModelName(e.target.value)}
                      placeholder="输入模型 ID"
                      spellCheck={false}
                      className="w-[240px] font-mono text-meta"
                    />
                  </Row>
                )}
              </>
            ) : (
              <>
                <Row
                  label={
                    <span className="inline-flex items-center gap-2">
                      <Dot tone={detectingMagpie ? 'busy' : gateway ? 'ok' : gatewayErr ? 'error' : 'idle'} />
                      {gateway ? `已连接 · ${gateway.models.length} 个模型` : gatewayErr ? '未连接' : '待检测'}
                    </span>
                  }
                  hint={gateway ? `Magpie ${gateway.version}` : undefined}
                >
                  <Button size="sm" variant="secondary" disabled={detectingMagpie} onClick={() => void runDetectMagpie()}>
                    {detectingMagpie ? <Spinner /> : <RefreshCw />}
                    检测
                  </Button>
                </Row>

                {gatewayErr && (
                  <div className="px-4 py-2.5 text-ui text-zinc-600">
                    <span className="inline-flex items-center gap-2">
                      <Dot tone="error" />
                      {gatewayErr}
                    </span>
                  </div>
                )}

                <Row label="模型">
                  {gateway && gateway.models.length > 0 ? (
                    <Select value={modelName || undefined} onValueChange={setModelName}>
                      <SelectTrigger className="w-[240px] font-mono text-meta">
                        <SelectValue placeholder="选择模型" />
                      </SelectTrigger>
                      <SelectContent>
                        {gateway.models.filter((m) => !visible || visible.has(m)).map((m) => (
                          <SelectItem key={m} value={m} className="font-mono">
                            {m}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  ) : (
                    <Input
                      value={modelName}
                      onChange={(e) => setModelName(e.target.value)}
                      placeholder="模型 ID"
                      className="w-[240px] font-mono text-meta"
                    />
                  )}
                </Row>
              </>
            )}
            </div>
            {connectionMode !== 'magpie' && (
              <>
                <Row label="网络代理" hint={proxyMode === 'auto' && detectedProxy !== null ? detectedProxy || '未发现本机代理，将直接连接' : undefined}>
                  <Segmented<ProxyMode> size="sm" value={proxyMode} onValueChange={setProxyMode} options={[{value:'off',label:'关闭'},{value:'auto',label:'自动识别'},{value:'manual',label:'手动'}]} />
                </Row>
                {proxyMode === 'manual' && <Row label="代理地址"><Input aria-label="代理地址" value={proxyUrl} onChange={(e) => setProxyUrl(e.target.value)} placeholder="http://127.0.0.1:7897" className="w-[230px] font-mono text-meta" /></Row>}
              </>
            )}
            <Row
              label="连接测试"
              hint={
                testResult ? (
                  <span className="inline-flex items-center gap-1.5">
                    <Dot tone="ok" />
                    {testResult}
                  </span>
                ) : testingConn ? '只发送合成样例，最多 30 秒' : runtime?.version ? (
                  <span className="font-mono tabular-nums">{runtime.version}</span>
                ) : undefined
              }
            >
              <Button
                size="sm"
                variant="secondary"
                disabled={saving}
                onClick={() => testingConn ? stopCheck() : void handleTestConnection()}
              >
                {testingConn && <Spinner />}
                {testingConn ? '停止' : '测试'}
              </Button>
            </Row>
          </Section>

          <Section title="数据授权">
            <label className="flex cursor-pointer items-center gap-3 px-4 py-3">
              <Checkbox
                checked={consentGranted && (!needsReconsent || confirmTransfer)}
                onCheckedChange={(checked) => {
                  const val = checked === true;
                  setConsentGranted(val);
                  setConfirmTransfer(val);
                }}
              />
              <span className="text-ui text-zinc-600">允许将素材、截图与项目只读片段发送至所选服务</span>
            </label>
          </Section>

          <Section title="自动化">
            <Row label="自动归类" hint="按项目画像匹配素材">
              <Switch checked={autoRouteEnabled} onCheckedChange={setAutoRouteEnabled} aria-label="自动归类" />
            </Row>
            <Row label="今日自动规划" hint="有新增素材才开始 45 秒倒计时">
              <Switch
                checked={autoPlanTodayEnabled}
                onCheckedChange={setAutoPlanTodayEnabled}
                aria-label="今日自动规划"
              />
            </Row>
            <Row label="夜间规划" hint="每晚整理明日计划">
              {nightlyEnabled && (
                <div className="flex items-center gap-1.5 animate-text-blur">
                  <Select value={hour} onValueChange={(h) => setNightlyTime(`${h}:${minute}`)}>
                    <SelectTrigger className="h-8 w-[68px] font-mono tabular-nums">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {HOURS.map((h) => (
                        <SelectItem key={h} value={h} className="font-mono tabular-nums">
                          {h}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <span className="font-mono text-ui text-zinc-400">:</span>
                  <Select value={minute} onValueChange={(m) => setNightlyTime(`${hour}:${m}`)}>
                    <SelectTrigger className="h-8 w-[68px] font-mono tabular-nums">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {minuteOptions.map((m) => (
                        <SelectItem key={m} value={m} className="font-mono tabular-nums">
                          {m}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              )}
              <Switch checked={nightlyEnabled} onCheckedChange={setNightlyEnabled} aria-label="夜间规划" />
            </Row>
          </Section>

          {!viaAPI && <Section title="高级">
            <Row
              label="Codex"
              hint={
                <span className="font-mono">
                  {codexPath || runtime?.path || '自动'}
                </span>
              }
            >
              <Button size="sm" variant="secondary" onClick={() => void handlePickBinary()}>
                选择
              </Button>
              <Button
                size="sm"
                variant="ghost"
                disabled={!codexPath}
                onClick={() => setCodexPath('')}
              >
                自动
              </Button>
            </Row>
          </Section>}

          <Section title="AI Skill 联动">
            <Row
              label="本地控制服务"
              hint={
                controlStatus?.running
                  ? '已就绪 · 外部 AI 可通过 Skill 读取待办与原文、标记 #n 完成（含 PR 模式校验）'
                  : '仅在桌面端运行时提供本地环回控制接口'
              }
            >
              <span className="inline-flex items-center gap-1.5 text-meta text-zinc-500">
                <Dot tone={controlStatus?.running ? 'ok' : 'idle'} />
                {controlStatus?.running ? '运行中' : '未启动'}
              </span>
            </Row>
            <Row
              label="一键安装 Skill"
              hint={
                Object.values(installedSkills).length > 0
                  ? `最近安装：${Object.values(installedSkills)[Object.values(installedSkills).length - 1]}`
                  : '安装后只需对外部 AI 说「看看待办」「做 #3」或「完成 #3」即可直接联动'
              }
            >
              {(
                [
                  { id: 'claude', label: 'Claude Code' },
                  { id: 'codex', label: 'Codex' },
                  { id: 'antigravity', label: 'Antigravity' },
                ] as const
              ).map((item) => (
                <Button
                  key={item.id}
                  size="sm"
                  variant="secondary"
                  disabled={Boolean(installingSkill)}
                  onClick={() => void handleInstallSkill(item.id, item.label)}
                >
                  {installingSkill === item.id && <Spinner />}
                  {installedSkills[item.id] ? `${item.label} ✓` : item.label}
                </Button>
              ))}
            </Row>
            <Row
              label="其他 AI 工具"
              hint="复制通用安装提示词发给 Cursor、Windsurf、OpenCode、Cline 等任意 AI，自动完成安装与连通测试"
            >
              <Button
                size="sm"
                variant="secondary"
                disabled={copyingSkillPrompt}
                onClick={() => void handleCopySkillInstallPrompt()}
              >
                {copyingSkillPrompt ? <Spinner /> : copiedSkillPrompt ? <Check /> : <Copy />}
                {copiedSkillPrompt ? '已复制' : '复制通用安装提示词'}
              </Button>
            </Row>
          </Section>

          <Section title="存储与缓存">
            <Row
              label="本地存储"
              hint={
                storageStats
                  ? `数据库 ${formatBytes(storageStats.databaseBytes)} · 截图 ${storageStats.imageCount} 张（${formatBytes(storageStats.imageBytes)}）`
                  : '按需统计数据库和截图用量'
              }
            >
              <Button size="sm" variant="ghost" onClick={() => void refreshStorageStats(retentionDays)}>统计</Button>
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  clearThumbnailCache();
                  onToast('已释放图片内存缓存');
                }}
              >
                释放图片缓存
              </Button>
            </Row>
            <Row
              label="清理历史记录"
              hint={
                storageStats
                  ? storageStats.oldTodoCount + storageStats.oldPlanCount + storageStats.oldRunCount > 0
                    ? `${retentionDays} 天前有 ${storageStats.oldTodoCount} 条素材、${storageStats.oldPlanCount} 份计划可清理`
                    : `${retentionDays} 天前暂无历史记录`
                  : '仅清理历史日期，不影响今日与未来计划'
              }
            >
              <Select
                value={String(retentionDays)}
                onValueChange={(val) => {
                  const days = Number(val);
                  setRetentionDays(days);
                  void refreshStorageStats(days);
                }}
              >
                <SelectTrigger className="h-8 w-[108px]">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="7">保留 7 天</SelectItem>
                  <SelectItem value="30">保留 30 天</SelectItem>
                  <SelectItem value="90">保留 90 天</SelectItem>
                </SelectContent>
              </Select>
              <Button
                size="sm"
                variant="secondary"
                disabled={
                  cleaningHistory ||
                  !storageStats ||
                  storageStats.oldTodoCount + storageStats.oldPlanCount + storageStats.oldRunCount === 0
                }
                onClick={() => setConfirmCleanupOpen(true)}
              >
                {cleaningHistory ? <Spinner /> : <Trash2 />}
                清理
              </Button>
            </Row>
          </Section>


          {error && <div className={errCard}>{error}</div>}
        </DialogBody>

        <DialogFooter>
          <Button variant="secondary" onClick={onClose}>
            取消
          </Button>
          <Button
            variant="primary"
            disabled={saving}
            onClick={async () => {
              const saved = await handleSave();
              if (saved) {
                onToast('已保存');
                onClose();
              }
            }}
          >
            {saving && <Spinner />}
            保存
          </Button>
        </DialogFooter>
      </DialogContent>

      <AlertDialog open={confirmCleanupOpen} onOpenChange={setConfirmCleanupOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>清理 {retentionDays} 天前的历史记录？</AlertDialogTitle>
            <AlertDialogDescription>
              将移除 {retentionDays} 天前的历史素材、旧计划与未引用截图，并压缩数据库。今日及之后的素材与计划不会被改动。
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction destructive onClick={() => void handleCleanupHistory()}>
              确认清理
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Dialog>
  );
}
