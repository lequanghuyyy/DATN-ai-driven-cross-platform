import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { ChannelsPage } from './ChannelsPage';

afterEach(() => {
  cleanup();
  window.history.replaceState({}, '', '/channels');
});

async function renderChannels() {
  render(<ChannelsPage mode="default" />);
  await waitFor(() => expect(screen.getByLabelText('Configured channel endpoints')).toBeInTheDocument());
}

describe('ChannelsPage', () => {
  it('renders endpoint topology metrics and guarded actions', async () => {
    await renderChannels();
    expect(screen.getByLabelText('Chỉ số kênh mẫu')).toHaveTextContent('384 / 386');
    expect(screen.getByText('Shopee Singapore')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Kết nối kênh' })).toBeDisabled();
  });

  it('combines environment and connection filters', async () => {
    await renderChannels();
    fireEvent.change(screen.getByLabelText('Environment'), { target: { value: 'sandbox' } });
    expect(screen.getByLabelText('Configured channel endpoints')).toHaveTextContent('Shopee Singapore');
    expect(screen.getByLabelText('Configured channel endpoints')).not.toHaveTextContent('Flagship POS Counter');
    fireEvent.change(screen.getByLabelText('Connection'), { target: { value: 'connected' } });
    expect(screen.getByRole('heading', { name: 'Không có endpoint phù hợp' })).toBeInTheDocument();
  });

  it('searches and opens the typed channel detail route', async () => {
    await renderChannels();
    fireEvent.change(screen.getByLabelText('Tìm endpoint'), { target: { value: 'TikTok' } });
    await waitFor(() => expect(screen.getByText((_, element) => element?.tagName === 'P' && element.textContent === '1 endpoints phù hợp')).toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: 'Mở endpoint' }));
    expect(window.location.pathname).toBe('/channels/30000000-0000-4000-8000-000000000002');
  });

  it('keeps explicit empty and error states', async () => {
    const { unmount } = render(<ChannelsPage mode="empty" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Chưa cấu hình kênh' })).toBeInTheDocument());
    unmount();
    render(<ChannelsPage mode="error" />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Không thể kết nối API'));
  });
});
