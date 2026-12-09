export interface OrderProgressStep {
  label: string;
  icon: string;
}

export function OrderProgressSteps({ steps, currentStep, label = 'Các bước quy trình' }: {
  steps: readonly OrderProgressStep[];
  currentStep: number;
  label?: string;
}) {
  return <nav aria-label={label} className="min-w-0 pb-1 pt-2">
    <ol className="grid grid-cols-5 gap-2 text-center font-body text-caption">
      {steps.map((step, index) => {
        const isPast = currentStep > index;
        const isCurrent = currentStep === index;
        return <li key={step.label} aria-current={isCurrent ? 'step' : undefined} className="flex min-w-0 flex-col items-center">
          <div className={`grid size-9 place-items-center rounded-full border text-sm transition-colors ${
            isCurrent ? 'border-channel-accent bg-channel-accent font-bold text-pure-white ring-4 ring-channel-accent/20'
              : isPast ? 'border-carbon bg-carbon text-pure-white'
                : 'border-outline-variant bg-surface-container text-graphite'
          }`}>
            <span className="material-symbols-outlined text-[18px]" aria-hidden="true">{isPast ? 'check' : step.icon}</span>
          </div>
          <span className={`mt-2 block text-[11px] leading-tight ${isCurrent ? 'font-bold text-on-surface' : isPast ? 'font-medium text-on-surface' : 'font-medium text-graphite/70'}`}>{step.label}</span>
        </li>;
      })}
    </ol>
  </nav>;
}
