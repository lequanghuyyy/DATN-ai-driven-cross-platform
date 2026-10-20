import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ChannelDetailPage } from './ChannelDetailPage';

const { getChannel, listChannelMappings } = vi.hoisted(() => ({
  getChannel: vi.fn(),
  listChannelMappings: vi.fn(),
}));
vi.mock('../../api/channels', () => ({ getChannel, listChannelMappings }));

// The fixture path is the one this file is about, so the live read has to fail first — and it
// has to fail as an OUTAGE, not as an answer. A 404 is the server saying "no such channel",
// and the page is right to show an error for that instead of reaching for the prototype.
beforeEach(() => {
  getChannel.mockRejectedValue(new Error('Không kết nối được máy chủ. Hãy thử lại sau.'));
  listChannelMappings.mockRejectedValue(new Error('Không kết nối được máy chủ. Hãy thử lại sau.'));
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe('ChannelDetailPage', () => {
  it('renders Shopee fixture evidence and functional mapping filters', async () => {
    render(<ChannelDetailPage id="30000000-0000-4000-8000-000000000003" mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Shopee' })).toBeInTheDocument());
    expect(screen.getByRole('table')).toHaveTextContent('SP-SHOE-BLK-42');
    expect(screen.getByText('Chưa hỗ trợ kết nối với sàn này.')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('tab', { name: 'Chưa liên kết (2)' }));
    expect(screen.getByRole('table')).not.toHaveTextContent('HD-CHR-L');
    fireEvent.change(screen.getByLabelText('Lọc liên kết'), { target: { value: 'Trắng' } });
    await waitFor(() => expect(screen.getByRole('table')).toHaveTextContent('SP-SHOE-WHT-43'));
    // Re-linking is not implemented, and the button says so rather than failing silently when
    // pressed.
    expect(screen.getAllByRole('button', { name: 'Liên kết biến thể' })[0]).toBeDisabled();
  });

  it('handles channels without mappings and missing records', async () => {
    const { unmount } = render(<ChannelDetailPage id="30000000-0000-4000-8000-000000000001" mode="default" />);
    await waitFor(() => expect(screen.getByText('Kênh này chưa có liên kết SKU nào.')).toBeInTheDocument());
    unmount();
    render(<ChannelDetailPage id="missing" mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Không tìm thấy kênh' })).toBeInTheDocument());
  });
});
