import { useCallback, useEffect, useState } from 'react';
import { createPortal } from 'react-dom';

function SuccessToast({ message, onDismiss }: { message: string; onDismiss: () => void }) {
  useEffect(() => {
    const timer = window.setTimeout(onDismiss, 6000);
    return () => window.clearTimeout(timer);
  }, [onDismiss]);

  return createPortal(
    <div className="fixed inset-x-4 bottom-[calc(5rem+env(safe-area-inset-bottom))] z-[100] flex items-start gap-3 rounded-card border border-badge-progress-text/20 bg-pure-white p-4 shadow-lg sm:left-auto sm:right-6 sm:max-w-md lg:bottom-6">
      <span aria-hidden="true" className="material-symbols-outlined text-badge-progress-text">check_circle</span>
      <p role="status" className="flex-1 pt-0.5 font-body text-body-sm font-semibold text-on-surface">{message}</p>
      <button type="button" onClick={onDismiss} aria-label="Đóng thông báo thành công" className="-m-1 rounded-control p-1 text-graphite hover:bg-surface-container focus-visible:outline-2 focus-visible:outline-carbon">
        <span aria-hidden="true" className="material-symbols-outlined">close</span>
      </button>
    </div>, document.body,
  );
}

export function useSuccessToast() {
  const [notice, setNotice] = useState<{ message: string; id: number } | null>(null);
  const showSuccess = useCallback((message: string) => setNotice((current) => ({ message, id: (current?.id ?? 0) + 1 })), []);
  const dismiss = useCallback(() => setNotice(null), []);
  return { showSuccess, successToast: notice ? <SuccessToast key={notice.id} message={notice.message} onDismiss={dismiss} /> : null };
}
