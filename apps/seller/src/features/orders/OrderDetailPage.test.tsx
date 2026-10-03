import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { OrderDetailPage } from './OrderDetailPage';

afterEach(() => cleanup());

describe('OrderDetailPage', () => {
  it('reuses the order dossier and keeps all unsupported actions disabled', async () => {
    render(<OrderDetailPage id="20000000-0000-4000-8000-000000000001" mode="default" />);
    await waitFor(() => expect(screen.getByLabelText('Chi tiết ORD-DEMO-001')).toBeInTheDocument());
    expect(screen.getByText('SHOE-001-BLK-42')).toBeInTheDocument();
    expect(screen.getByText('Not backend evidence')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Pick slip' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Return' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeDisabled();
  });

  it('renders a missing order state', async () => {
    render(<OrderDetailPage id="missing" mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Không tìm thấy đơn' })).toBeInTheDocument());
  });
});
