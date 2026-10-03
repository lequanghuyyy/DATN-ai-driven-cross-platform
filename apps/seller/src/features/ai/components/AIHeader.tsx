import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';

export function AIHeader() {
  return <header className="flex flex-col justify-between gap-5 lg:flex-row lg:items-end"><div><div className="mb-3 flex flex-wrap gap-2"><StatusBadge tone="neutral">Decision support</StatusBadge><StatusBadge tone="warning">ai_ready: false</StatusBadge></div><h1 className="font-display text-[clamp(2rem,5vw,3rem)] font-bold tracking-tight text-on-surface">AI & Automation</h1><p className="mt-3 max-w-3xl font-body text-body-sm leading-6 text-on-surface-variant">Review model fixtures, inspect score semantics và giữ human governance tách biệt khỏi inventory business logic.</p></div><div className="flex flex-wrap gap-2"><Button variant="secondary" disabled title="Chưa có inference log API">Inference logs</Button><Button disabled title="Chưa có AI policy API">Policy & governance</Button></div></header>;
}
