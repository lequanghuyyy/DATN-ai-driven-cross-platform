import type { ReactNode } from 'react';
import { presentApiError } from '../../core/api-error';

export function LoadingState({ label = 'Đang tải dữ liệu mẫu…' }: { label?: string }) {
  return <div className="screen-state" aria-live="polite" aria-busy="true"><span className="state-mark">◌</span><p>{label}</p></div>;
}

export function EmptyState({ title, detail }: { title: string; detail: string }) {
  return <div className="screen-state"><span className="state-mark">—</span><h2>{title}</h2><p>{detail}</p></div>;
}

export function ErrorState({ error, retry }: { error: unknown; retry: () => void }) {
  const presentation = presentApiError(error);
  return <div className="screen-state state-error" role="alert"><span className="state-mark">!</span><h2>{presentation.title}</h2><p>{presentation.detail}</p>{presentation.requestId && <p>Request ID: <code>{presentation.requestId}</code></p>}<button type="button" className="button-ghost" onClick={retry}>Thử lại</button></div>;
}

export function PageHeader({ eyebrow, title, description, children }: { eyebrow: string; title: string; description: string; children?: ReactNode }) {
  return <header className="page-header"><div><p className="eyebrow">{eyebrow}</p><h1>{title}</h1><p className="page-description">{description}</p></div>{children}</header>;
}
