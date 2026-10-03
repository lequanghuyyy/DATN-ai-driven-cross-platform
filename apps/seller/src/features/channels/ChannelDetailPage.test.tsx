import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { ChannelDetailPage } from './ChannelDetailPage';

afterEach(() => cleanup());

describe('ChannelDetailPage', () => {
  it('renders Shopee fixture evidence and functional mapping filters', async () => {
    render(<ChannelDetailPage id="30000000-0000-4000-8000-000000000003" mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Shopee Singapore' })).toBeInTheDocument());
    expect(screen.getByRole('table')).toHaveTextContent('SP-SHOE-BLK-42');
    expect(screen.getByText('Marketplace adapter chưa được triển khai.')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('tab', { name: 'Unmapped (2)' }));
    expect(screen.getByRole('table')).not.toHaveTextContent('HD-CHR-L');
    fireEvent.change(screen.getByLabelText('Lọc mapping'), { target: { value: 'WHITE' } });
    await waitFor(() => expect(screen.getByRole('table')).toHaveTextContent('SP-SHOE-WHT-43'));
    expect(screen.getByRole('button', { name: 'Map variant' })).toBeDisabled();
  });

  it('handles endpoints without mappings and missing records', async () => {
    const { unmount } = render(<ChannelDetailPage id="30000000-0000-4000-8000-000000000001" mode="default" />);
    await waitFor(() => expect(screen.getByText('Endpoint này chưa có mapping fixture.')).toBeInTheDocument());
    unmount();
    render(<ChannelDetailPage id="missing" mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Không tìm thấy kênh' })).toBeInTheDocument());
  });
});
