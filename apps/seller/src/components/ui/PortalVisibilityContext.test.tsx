import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import { Modal } from './Modal';
import { PortalVisibilityProvider } from './PortalVisibilityContext';

afterEach(cleanup);

it('hides a retained tab dialog when an enclosing workspace is hidden', () => {
  const content = (active: boolean) => <PortalVisibilityProvider active={active}>
    <PortalVisibilityProvider active>
      <Modal open onClose={() => {}} title="Retained dialog">Draft content</Modal>
    </PortalVisibilityProvider>
  </PortalVisibilityProvider>;
  const { rerender } = render(content(true));
  expect(screen.getByRole('dialog')).toBeInTheDocument();
  rerender(content(false));
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  rerender(content(true));
  expect(screen.getByRole('dialog')).toHaveTextContent('Draft content');
});
