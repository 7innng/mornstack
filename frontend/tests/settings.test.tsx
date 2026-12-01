// @vitest-environment jsdom
import React, { act } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { SettingsModal } from '../src/components/SettingsModal';
import { api } from '../src/lib/api';
import type { Settings } from '../src/types';

vi.mock('../src/lib/api', () => ({api: {
  checkConnection: vi.fn(), cancelConnectionCheck: vi.fn(async () => {}),
  detectMagpie: vi.fn(), detectLocalProxy: vi.fn(async () => ''),
  getStorageStats: vi.fn(), getCodexAuthStatus: vi.fn(), listDirectModels: vi.fn(),
  updateSettings: vi.fn()
}}));

const settings: Settings = {
  connectionMode: 'magpie', model: 'openai/gpt-test', baseUrl: '', hasApiKey: false,
  contextWindow: 0, proxyMode: 'off', proxyUrl: '', codexPath: '', consentGranted: false,
  nightlyEnabled: false, nightlyTime: '23:00', autoRouteEnabled: true, autoPlanTodayEnabled: false
};
let root: ReturnType<typeof createRoot>;
beforeEach(() => {
  vi.clearAllMocks();
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  vi.stubGlobal('ResizeObserver', class { observe(){} disconnect(){} unobserve(){} });
  root = createRoot(document.createElement('div'));
});
afterEach(async () => { await act(async () => root.unmount()); vi.unstubAllGlobals(); });

function render(open: boolean, config = settings) {
  return act(async () => root.render(<SettingsModal open={open} settings={config} loginStatus={null}
    onClose={() => {}} onSaved={() => {}} onToast={() => {}} />));
}
async function click(label: string) {
  const b = [...document.querySelectorAll('button')].find((button) => button.textContent?.trim() === label);
  expect(b).toBeDefined();
  await act(async () => b!.click());
}

test('detect a gateway on demand and keep a slow probe cancellable without saving', async () => {
  vi.mocked(api.detectMagpie).mockResolvedValue({ baseUrl:'http://localhost/v1', version:'test',
    models: Array.from({length:300}, (_,i)=>'gpt-example-'+i) });
  let finish!: (x: {path:string;version:string;source:string}) => void;
  vi.mocked(api.checkConnection).mockImplementation(() => new Promise(resolve => { finish=resolve; }));
  await render(true);
  expect(api.detectMagpie).not.toHaveBeenCalled();
  expect(api.getStorageStats).not.toHaveBeenCalled();
  await click('检测');
  expect(document.body.textContent).toContain('300 个模型');
  expect(document.querySelector('[aria-label="筛选模型"]')).not.toBeNull();
  await click('测试');
  expect(api.checkConnection).toHaveBeenCalledTimes(1);
  expect(api.updateSettings).not.toHaveBeenCalled();
  expect((Array.from(document.querySelectorAll('button')).find(b=>b.textContent==='保存'))?.disabled).toBe(false);
  await click('停止');
  expect(api.cancelConnectionCheck).toHaveBeenCalledWith(vi.mocked(api.checkConnection).mock.calls[0][0]);
  await act(async () => finish({path:'', version:'1', source:'mock'}));
  expect(document.body.textContent).not.toContain('模型已响应');
  await click('测试');
  await render(false);
  expect(api.cancelConnectionCheck).toHaveBeenCalledTimes(2);
});

test('switch from API + Codex to API direct and test without a Codex path', async () => {
  const configured: Settings = {
    ...settings, connectionMode: 'custom', model: 'example/vision', baseUrl: 'https://example.com/v1', hasApiKey: true,
  };
  vi.mocked(api.checkConnection).mockResolvedValue({ path: '', version: '', source: 'api' });
  await render(true, configured);
  await click('API 直连');
  expect((document.querySelector('[aria-label="模型 ID"]') as HTMLInputElement).value).toBe('example/vision');
  expect(document.body.textContent).not.toContain('上下文窗口');
  expect(document.body.textContent).toContain('无需安装 Codex');
  expect([...document.querySelectorAll('button')].some(b => b.textContent?.trim() === '选择')).toBe(false);
  await click('测试');
  const draft = vi.mocked(api.checkConnection).mock.calls[0][1];
  expect(draft.connectionMode).toBe('api');
  expect(draft.baseUrl).toBe('https://example.com/v1');
  expect(draft.hasApiKey).toBe(true);
  expect(document.body.textContent).toContain('工具调用与输出通过');
  expect(api.getCodexAuthStatus).not.toHaveBeenCalled();
  expect(api.listDirectModels).not.toHaveBeenCalled();
  expect(api.updateSettings).not.toHaveBeenCalled();
});
