import type { KeyboardEvent } from 'react';

export const channelWorkspaceTabs = [
  { id: 'overview', label: 'Tổng quan', icon: 'dashboard' },
  { id: 'products', label: 'Sản phẩm', icon: 'sell' },
  { id: 'inventory', label: 'Tồn kho', icon: 'inventory_2' },
  { id: 'orders', label: 'Đơn hàng', icon: 'receipt_long' },
  { id: 'history', label: 'Lịch sử', icon: 'history' },
  { id: 'settings', label: 'Cấu hình', icon: 'settings' },
] as const;

export type ChannelWorkspaceTab = typeof channelWorkspaceTabs[number]['id'];

export function isChannelWorkspaceTab(value: string | null): value is ChannelWorkspaceTab {
  return channelWorkspaceTabs.some((tab) => tab.id === value);
}

export function ChannelWorkspaceTabs({ value, onChange }: { value: ChannelWorkspaceTab; onChange: (tab: ChannelWorkspaceTab) => void }) {
  const handleKey = (event: KeyboardEvent<HTMLButtonElement>) => {
    const currentIndex = channelWorkspaceTabs.findIndex((tab) => tab.id === value);
    let nextIndex = currentIndex;
    if (event.key === 'ArrowRight' || event.key === 'ArrowDown') nextIndex = (currentIndex + 1) % channelWorkspaceTabs.length;
    else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') nextIndex = (currentIndex - 1 + channelWorkspaceTabs.length) % channelWorkspaceTabs.length;
    else if (event.key === 'Home') nextIndex = 0;
    else if (event.key === 'End') nextIndex = channelWorkspaceTabs.length - 1;
    else return;
    event.preventDefault();
    const next = channelWorkspaceTabs[nextIndex];
    if (!next) return;
    onChange(next.id);
    document.getElementById(`channel-workspace-tab-${next.id}`)?.focus();
  };

  return <nav className="grid w-full grid-cols-2 gap-1 rounded-card border border-outline-variant/50 bg-pure-white p-1 sm:grid-cols-3 xl:grid-cols-6" role="tablist" aria-label="Mục quản lý kênh">
    {channelWorkspaceTabs.map((tab) => <button
      id={`channel-workspace-tab-${tab.id}`}
      key={tab.id}
      type="button"
      role="tab"
      aria-selected={value === tab.id}
      aria-controls={value === tab.id ? `channel-workspace-panel-${tab.id}` : undefined}
      tabIndex={value === tab.id ? 0 : -1}
      onClick={() => onChange(tab.id)}
      onKeyDown={handleKey}
      className={`flex min-h-10 min-w-0 items-center justify-center gap-2 rounded-control px-2 py-2 font-body text-xs font-semibold transition-colors sm:text-sm ${value === tab.id ? 'bg-carbon text-pure-white shadow-sm' : 'text-on-surface-variant hover:bg-surface-container-low hover:text-on-surface'}`}
    ><span className="material-symbols-outlined text-base" aria-hidden="true">{tab.icon}</span><span className="truncate">{tab.label}</span></button>)}
  </nav>;
}
