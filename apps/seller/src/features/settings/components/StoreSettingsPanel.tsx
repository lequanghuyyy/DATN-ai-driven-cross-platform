import { MockDataNotice } from '../../../components/common/MockDataNotice';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import type { StoreSettingsFixture } from '../settings.types';

export function StoreSettingsPanel({ store }: { store: StoreSettingsFixture }) {
  const fields = [
    { id: 'store-name', label: 'Store name', value: store.name, hint: 'Public marketplace descriptor in the source template.' },
    { id: 'store-code', label: 'Store code', value: store.code, hint: 'Canonical fixture identifier.' },
    { id: 'registered-name', label: 'Registered entity', value: store.registeredName, hint: 'Legal entity reference; not verified by runtime.' },
    { id: 'contact-phone', label: 'Contact phone', value: store.phone, hint: 'Fixture operations contact.' },
    { id: 'support-email', label: 'Support email', value: store.email, hint: 'No notification delivery is configured.' },
    { id: 'hq-address', label: 'Headquarters', value: store.address, hint: 'Fixture billing address.' },
    { id: 'timezone', label: 'Default timezone', value: store.timezone, hint: 'No server preference endpoint.' },
    { id: 'currency', label: 'Base currency', value: store.currency, hint: 'Display reference only.' },
  ] as const;
  return (
    <section className="grid gap-5" aria-labelledby="store-panel-title">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between"><div className="min-w-0"><p className="font-body text-caption font-bold uppercase tracking-[0.14em] text-graphite">Reference manifest / 01</p><h2 className="mt-1 whitespace-nowrap font-display text-2xl font-bold text-on-surface" id="store-panel-title">Store profile</h2><p className="mt-0.5 font-body text-body-sm text-graphite">{store.name}</p></div><span className="w-fit shrink-0 rounded-full bg-secondary-fixed px-3 py-1 font-body text-caption font-bold text-on-surface">READ-ONLY FIXTURE</span></div>
      <MockDataNotice className="mb-0" detail="Store identity, routing và fulfillment association chưa có API. Các field được khóa để không tạo cảm giác đã lưu cấu hình." />
      <div className="rounded-card border border-outline-variant/60 bg-pure-white p-5 shadow-card sm:p-7">
        <div className="grid gap-6 md:grid-cols-2">{fields.map((field) => <Input className="cursor-default bg-surface-container-low font-mono text-body-sm" id={field.id} key={field.id} label={field.label} value={field.value} hint={field.hint} readOnly />)}</div>
        <div className="mt-7 grid gap-3 border-y border-outline-variant/50 py-5 md:grid-cols-2">
          <div className="flex items-start gap-3"><span className="material-symbols-outlined text-xl text-graphite" aria-hidden="true">hub</span><div><strong className="font-body text-body-sm text-on-surface">Default channel reference</strong><p className="mt-1 font-body text-caption text-graphite">{store.defaultChannel}</p></div></div>
          <div className="flex items-start gap-3"><span className="material-symbols-outlined text-xl text-graphite" aria-hidden="true">local_shipping</span><div><strong className="font-body text-body-sm text-on-surface">Fulfillment reference</strong><p className="mt-1 font-body text-caption text-graphite">{store.fulfillmentSource}</p></div></div>
        </div>
        <div className="mt-5 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between"><p className="font-body text-caption leading-5 text-graphite">Không có persistence endpoint cho merchant configuration.</p><div className="flex gap-2"><Button variant="secondary" disabled>Discard changes</Button><Button disabled>Save changes</Button></div></div>
      </div>
    </section>
  );
}
