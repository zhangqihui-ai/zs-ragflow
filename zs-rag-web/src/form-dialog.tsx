import { useId, useLayoutEffect, useRef, type FormEvent, type ReactNode } from 'react';
import { createPortal } from 'react-dom';

export function FormDialog({ title, submitLabel, busy, submitDisabled, danger, error, onSubmit, onDismiss, container, children }: {
  title: string;
  submitLabel: string;
  busy: boolean;
  submitDisabled?: boolean;
  danger?: boolean;
  error?: string;
  onSubmit: (event: FormEvent<HTMLFormElement>) => void;
  onDismiss: () => void;
  container?: HTMLElement;
  children: ReactNode;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const titleId = useId();

  useLayoutEffect(() => {
    const element = dialog.current;
    const trigger = document.activeElement;
    element?.showModal();
    return () => {
      element?.close();
      if (container && trigger instanceof HTMLElement && trigger.isConnected) {
        trigger.focus({ preventScroll: true });
      }
    };
  }, [container]);

  function cancel(event: FormEvent<HTMLDialogElement>) {
    event.preventDefault();
    if (!busy) onDismiss();
  }

  const content = (
    <dialog className="form-dialog panel" ref={dialog} aria-labelledby={titleId} onCancel={cancel}>
      <h2 id={titleId}>{title}</h2>
      <form className="form-dialog-fields" onSubmit={onSubmit} aria-busy={busy}>
        {children}
        {error && <p className="auth-error" role="alert">{error}</p>}
        <footer className="form-dialog-actions">
          <button className="button" type="button" onClick={onDismiss} disabled={busy}>取消</button>
          <button className={'button ' + (danger ? 'dataset-danger' : 'auth-primary')}
            type="submit" disabled={busy || submitDisabled}>
            {busy ? '处理中…' : submitLabel}
          </button>
        </footer>
      </form>
    </dialog>
  );
  return container ? createPortal(content, container) : content;
}
