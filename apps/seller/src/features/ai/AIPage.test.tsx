import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { AIPage } from './AIPage';

afterEach(() => {
  cleanup();
  window.history.replaceState({}, '', '/ai');
});

async function renderAI() {
  render(<AIPage mode="default" />);
  await waitFor(() => expect(screen.getByLabelText('AI recommendation fixtures')).toBeInTheDocument(), { timeout: 3000 });
}

describe('AIPage', () => {
  it('renders guarded recommendation fixtures without executable actions', async () => {
    await renderAI();
    expect(screen.getByLabelText('Chỉ số AI fixture')).toHaveTextContent('Not deployed');
    expect(screen.getByText('Safety buffer review')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Policy & governance' })).toBeDisabled();
    expect(screen.getByRole('heading', { name: 'Mathematical rule guardrail' })).toBeInTheDocument();
  });

  it('filters recommendations by scope and status', async () => {
    await renderAI();
    fireEvent.change(screen.getByLabelText('Tìm recommendation'), { target: { value: 'GATEWAY-SG-01' } });
    await waitFor(() => expect(screen.getByLabelText('AI recommendation fixtures')).toHaveTextContent('Sync health monitor'));
    expect(screen.getByLabelText('AI recommendation fixtures')).not.toHaveTextContent('Safety buffer review');
    fireEvent.change(screen.getByLabelText('Trạng thái review'), { target: { value: 'stable' } });
    expect(screen.getByRole('heading', { name: 'Không có recommendation phù hợp' })).toBeInTheDocument();
  });

  it('switches to model and fallback evidence sections', async () => {
    await renderAI();
    fireEvent.click(screen.getByRole('tab', { name: 'Model registry (4)' }));
    expect(screen.getByRole('heading', { name: 'Model configuration fixtures' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Configure model' })).toBeDisabled();
    fireEvent.click(screen.getByRole('tab', { name: 'Fallback & guardrails' }));
    expect(screen.getByRole('heading', { name: 'Zero-silent-mutation policy' })).toBeInTheDocument();
  });

  it('opens the existing recommendation detail route', async () => {
    await renderAI();
    fireEvent.click(screen.getAllByRole('button', { name: 'Review detail' })[0]!);
    expect(window.location.pathname).toBe('/ai/40000000-0000-4000-8000-000000000001');
  });

  it('keeps explicit empty and error states', async () => {
    const { unmount } = render(<AIPage mode="empty" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Chưa có khuyến nghị' })).toBeInTheDocument());
    unmount();
    render(<AIPage mode="error" />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể kết nối API'));
  });
});
