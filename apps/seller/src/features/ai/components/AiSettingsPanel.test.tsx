import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestError } from '../../../core/api-error';
import type { AiFeatureSetting, AiSettings } from '../../../api/ai';
import { AiSettingsPanel } from './AiSettingsPanel';

const { getAiSettings, setAiSetting, getAiSettingHistory } = vi.hoisted(() => ({
  getAiSettings: vi.fn(),
  setAiSetting: vi.fn(),
  getAiSettingHistory: vi.fn(),
}));
vi.mock('../../../api/ai', () => ({ getAiSettings, setAiSetting, getAiSettingHistory }));

function feature(overrides: Partial<AiFeatureSetting> & Pick<AiFeatureSetting, 'key'>): AiFeatureSetting {
  return {
    label: overrides.key, question: `Câu hỏi của ${overrides.key}?`, default: 'a', selected: 'a', saved: false, params: {}, ready: true,
    options: [
      { key: 'a', label: 'Cách A', description: 'Mô tả A', available: true },
      { key: 'b', label: 'Cách B', description: 'Mô tả B', available: true },
    ],
    ...overrides,
  };
}

const settings = (features: AiFeatureSetting[]): AiSettings => ({ features });

beforeEach(() => {
  getAiSettings.mockResolvedValue(settings([
    feature({ key: 'allocation', label: 'Đề xuất chia hàng theo kênh' }),
  ]));
  getAiSettingHistory.mockResolvedValue([]);
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

async function renderPanel(canChange: boolean) {
  render(<AiSettingsPanel mode="default" canChange={canChange} />);
  await waitFor(() => expect(screen.getByRole('heading', { name: 'Chọn cách AI làm việc' })).toBeInTheDocument());
}

describe('AiSettingsPanel', () => {
  it('shows each feature with its choices, the default marked, and nothing saved yet', async () => {
    await renderPanel(true);
    const card = screen.getByRole('radiogroup', { name: 'Cách làm của Đề xuất chia hàng theo kênh' });
    expect(within(card).getByRole('radio', { name: /Cách A/ })).toBeChecked();
    expect(within(card).getByRole('radio', { name: /Cách B/ })).not.toBeChecked();
    expect(screen.getByText('Cách A (mặc định)')).toBeInTheDocument();
    expect(screen.getByText('mặc định')).toBeInTheDocument();
    expect(screen.getByText('Đang dùng: Cách A')).toBeInTheDocument();
  });

  it('lists an option this deployment cannot run, disabled, with the reason', async () => {
    getAiSettings.mockResolvedValue(settings([feature({
      key: 'sync_monitor', label: 'Giám sát đồng bộ',
      options: [
        { key: 'a', label: 'Cách A', description: 'Mô tả A', available: false, reason: 'no_sync_monitor_configured' },
        { key: 'b', label: 'Cách B', description: 'Mô tả B', available: true },
      ],
      selected: 'a', ready: false, reason: 'no_sync_monitor_configured',
    })]));
    await renderPanel(true);
    expect(screen.getByRole('radio', { name: /Cách A/ })).toBeDisabled();
    expect(screen.getByText(/Chưa dùng được: Chưa kết nối dịch vụ theo dõi đồng bộ/)).toBeInTheDocument();
    // The server setting to fix it stays out of the sentence, in the tooltip.
    expect(screen.getByText(/Chưa dùng được:/)).toHaveAttribute('title', 'Cấu hình máy chủ: AI_SYNC_HEALTH_URL');
    // The SELECTED choice cannot run: the screen says so rather than looking configured.
    expect(screen.getByText('chưa chạy được')).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('Lựa chọn đang dùng chưa chạy được');
  });

  it('shows the LSTM as a choice that cannot be picked until the service has loaded its weights', async () => {
    getAiSettings.mockResolvedValue(settings([feature({
      key: 'demand_forecast', label: 'Dự báo bán hàng',
      options: [
        { key: 'a', label: 'Cách A', description: 'Mô tả A', available: true },
        { key: 'lstm', label: 'LSTM nhỏ (mạng nơ-ron)', description: 'Mạng nơ-ron nhỏ', available: false, reason: 'lstm_weights_not_loaded' },
      ],
    })]));
    await renderPanel(true);
    expect(screen.getByRole('radio', { name: /LSTM nhỏ/ })).toBeDisabled();
    expect(screen.getByText(/Chưa dùng được: Dịch vụ dự báo chưa nạp mô hình LSTM/)).toBeInTheDocument();
  });

  it('shows the first sentence of a description and keeps the rest one click away', async () => {
    getAiSettings.mockResolvedValue(settings([feature({
      key: 'daily_sku_forecast', label: 'Dự báo bán trong ngày (24 giờ)', default: 'poisson', selected: 'poisson',
      options: [
        { key: 'poisson', label: 'Mô hình học máy (Poisson)', description: 'Học từ lịch sử bán. Sai số ngang trung bình 7 ngày (0,373 so với 0,369).', available: true },
        { key: 'mean7', label: 'Trung bình 7 ngày', description: 'Đơn giản, dùng để so sánh', available: true },
      ],
    })]));
    await renderPanel(true);
    const poisson = screen.getByRole('radio', { name: /Mô hình học máy \(Poisson\)/ });
    expect(poisson).toBeChecked();
    expect(poisson).toHaveAccessibleName(/Học từ lịch sử bán\./);
    expect(poisson).not.toHaveAccessibleName(/0,373/);
    const details = screen.getByText('Chi tiết').closest('details')!;
    expect(details).toHaveTextContent('Sai số ngang trung bình 7 ngày (0,373 so với 0,369).');
    expect(screen.getAllByText('Chi tiết')).toHaveLength(1); // a one-sentence description has nothing to open
  });

  it('leaves everything read-only for someone who is not an administrator', async () => {
    await renderPanel(false);
    expect(screen.getByRole('radio', { name: /Cách B/ })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Lưu lựa chọn' })).toBeDisabled();
    expect(screen.getByText(/Chỉ quản trị viên được đổi lựa chọn/)).toBeInTheDocument();
  });

  it('saves a new choice on the server and then shows what the server returned', async () => {
    setAiSetting.mockResolvedValue(feature({ key: 'allocation', selected: 'b', saved: true, updated_at: '2026-11-18T10:00:00Z' }));
    await renderPanel(true);
    expect(screen.getByRole('button', { name: 'Lưu lựa chọn' })).toBeDisabled(); // nothing changed yet
    getAiSettings.mockResolvedValue(settings([feature({ key: 'allocation', label: 'Đề xuất chia hàng theo kênh', selected: 'b', saved: true, updated_at: '2026-11-18T10:00:00Z' })]));
    fireEvent.click(screen.getByRole('radio', { name: /Cách B/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Lưu lựa chọn' }));
    await waitFor(() => expect(setAiSetting).toHaveBeenCalledWith('allocation', 'b', undefined));
    await waitFor(() => expect(screen.getByText('Đang dùng: Cách B')).toBeInTheDocument());
    expect(screen.queryByText('mặc định', { selector: 'span' })).toBeNull();
    expect(screen.getByText(/Lần đổi gần nhất: 2026-11-18 10:00/)).toBeInTheDocument();
  });

  it('tells the screen that something changed so the forecast can be asked again', async () => {
    setAiSetting.mockResolvedValue(feature({ key: 'allocation', selected: 'b', saved: true }));
    const onChanged = vi.fn();
    render(<AiSettingsPanel mode="default" canChange onChanged={onChanged} />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Chọn cách AI làm việc' })).toBeInTheDocument());
    fireEvent.click(screen.getByRole('radio', { name: /Cách B/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Lưu lựa chọn' }));
    await waitFor(() => expect(onChanged).toHaveBeenCalledTimes(1));
  });

  it('shows the server error and keeps the old choice when saving fails', async () => {
    setAiSetting.mockRejectedValue(new ApiRequestError({ code: 'AI_OPTION_UNAVAILABLE', message: 'This deployment cannot run that option', request_id: 'r1' }, 409));
    await renderPanel(true);
    fireEvent.click(screen.getByRole('radio', { name: /Cách B/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Lưu lựa chọn' }));
    const alert = await screen.findByRole('alert');
    expect(alert).toBeInTheDocument();
    expect(screen.getByText('Đang dùng: Cách A')).toBeInTheDocument();
  });

  it('asks for the oversell penalty only for the dynamic buffer, and refuses a nonsense value', async () => {
    getAiSettings.mockResolvedValue(settings([feature({
      key: 'buffer', label: 'Hàng đệm an toàn', default: 'off', selected: 'off',
      options: [
        { key: 'off', label: 'Tắt', description: 'Không gợi ý', available: true },
        { key: 'dynamic', label: 'Động theo độ trễ đo thật', description: 'Theo p95', available: true },
      ],
    })]));
    setAiSetting.mockResolvedValue(feature({ key: 'buffer', selected: 'dynamic', saved: true }));
    await renderPanel(true);
    expect(screen.queryByLabelText(/gấp mấy lần/)).toBeNull();
    fireEvent.click(screen.getByRole('radio', { name: /Động theo độ trễ đo thật/ }));
    const input = screen.getByLabelText(/gấp mấy lần/) as HTMLInputElement;
    expect(input.value).toBe('3');
    fireEvent.change(input, { target: { value: '0' } });
    expect(screen.getByRole('alert')).toHaveTextContent('Nhập số từ 1 đến 1000');
    expect(screen.getByRole('button', { name: 'Lưu lựa chọn' })).toBeDisabled();
    fireEvent.change(input, { target: { value: '30' } });
    fireEvent.click(screen.getByRole('button', { name: 'Lưu lựa chọn' }));
    await waitFor(() => expect(setAiSetting).toHaveBeenCalledWith('buffer', 'dynamic', { penalty_ratio: 30 }));
  });

  it('shows the change history on request, newest first, naming who changed what', async () => {
    getAiSettingHistory.mockResolvedValue([
      { id: 2, feature: 'allocation', previous: 'a', selected: 'b', params: {}, changed_at: '2026-11-18T10:00:00Z', changed_by_email: 'admin@example.test' },
      { id: 1, feature: 'allocation', previous: 'b', selected: 'a', params: {}, changed_at: '2026-11-17T09:00:00Z' },
    ]);
    await renderPanel(true);
    fireEvent.click(screen.getByRole('button', { name: 'Xem lịch sử thay đổi' }));
    const list = await screen.findByRole('list', { name: /Lịch sử/ });
    const items = within(list).getAllByRole('listitem');
    expect(items).toHaveLength(2);
    expect(items[0]).toHaveTextContent('Cách A → Cách B');
    expect(items[0]).toHaveTextContent('admin@example.test');
    expect(getAiSettingHistory).toHaveBeenCalledWith('allocation', 10);
  });

  it('says so when nothing has been changed yet', async () => {
    await renderPanel(true);
    fireEvent.click(screen.getByRole('button', { name: 'Xem lịch sử thay đổi' }));
    expect(await screen.findByText(/Chưa có thay đổi nào/)).toBeInTheDocument();
  });

  it('shows an error, not an empty list, when the settings cannot be read', async () => {
    getAiSettings.mockRejectedValue(new Error('down'));
    render(<AiSettingsPanel mode="default" canChange />);
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.queryByRole('radio')).toBeNull();
  });

  it('keeps the calibrated weight out of the form and saves only the delay in seconds', async () => {
    const stockMode = (overrides: Partial<AiFeatureSetting> = {}) => feature({
      key: 'stock_mode', label: 'Chế độ tồn kho từng sản phẩm', default: 'suggest', selected: 'suggest',
      options: [
        { key: 'suggest', label: 'Chỉ gợi ý, tôi tự bấm áp dụng', description: 'So hai cách.', available: true },
        { key: 'restock', label: 'Tự áp dụng khi nhập hàng', description: 'Tính lại.', available: true },
        { key: 'auto', label: 'Tự áp dụng mỗi sáng', description: 'Tự đổi.', available: true },
        { key: 'off', label: 'Tắt', description: 'Không tính.', available: true },
      ],
      ...overrides,
    });
    getAiSettings.mockResolvedValue(settings([stockMode()]));
    setAiSetting.mockResolvedValue(stockMode({ selected: 'auto', saved: true }));
    await renderPanel(true);
    expect(screen.queryByLabelText(/Bán trùng một cái thì thiệt gấp mấy lần/)).toBeNull();
    const delay = screen.getByLabelText(/mất khoảng bao nhiêu phút/) as HTMLInputElement;
    expect(delay.value).toBe('5');
    expect(screen.getByRole('button', { name: 'Lưu lựa chọn' })).toBeDisabled();

    fireEvent.change(delay, { target: { value: '2000' } });
    expect(screen.getByRole('alert')).toHaveTextContent('Nhập số phút từ 0 đến 1440');
    expect(screen.getByRole('button', { name: 'Lưu lựa chọn' })).toBeDisabled();
    fireEvent.change(delay, { target: { value: '60' } });

    // Letting the AI act by itself is said plainly before it is saved.
    expect(screen.queryByRole('note')).toBeNull();
    fireEvent.click(screen.getByRole('radio', { name: /Tự áp dụng khi nhập hàng/ }));
    expect(screen.getByRole('note')).toHaveTextContent('chia lại toàn bộ tồn khả dụng');
    expect(screen.getByRole('note')).not.toHaveTextContent('08:00');
    fireEvent.click(screen.getByRole('radio', { name: /Tự áp dụng mỗi sáng/ }));
    expect(screen.getByRole('note')).toHaveTextContent('từ 08:00 đến trước 09:00');
    expect(screen.getByRole('note')).toHaveTextContent('Gợi ý tính muộn cần duyệt thủ công');
    fireEvent.click(screen.getByRole('button', { name: 'Lưu lựa chọn' }));
    await waitFor(() => expect(setAiSetting).toHaveBeenCalledWith('stock_mode', 'auto', { delay_seconds: 3600 }));
  });

  it('ignores legacy weights, shows saved delay, hides it when the feature is off, and explains an option that cannot run', async () => {
    getAiSettings.mockResolvedValue(settings([feature({
      key: 'stock_mode', label: 'Chế độ tồn kho từng sản phẩm', default: 'suggest', selected: 'suggest', saved: true, params: { coefficient: 8, delay_seconds: 30 },
      options: [
        { key: 'suggest', label: 'Chỉ gợi ý, tôi tự bấm áp dụng', description: 'So hai cách.', available: true },
        { key: 'auto', label: 'Tự áp dụng mỗi sáng', description: 'Tự đổi.', available: false, reason: 'no_allocation_engine' },
        { key: 'off', label: 'Tắt', description: 'Không tính.', available: true },
      ],
    })]));
    await renderPanel(true);
    expect(screen.queryByLabelText(/Bán trùng một cái thì thiệt gấp mấy lần/)).toBeNull();
    expect((screen.getByLabelText(/mất khoảng bao nhiêu phút/) as HTMLInputElement).value).toBe('0.5');
    expect(screen.getByRole('radio', { name: /Tự áp dụng mỗi sáng/ })).toBeDisabled();
    expect(screen.getByText('Chưa dùng được: Máy chủ này chưa nối bộ phân bổ với gợi ý')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('radio', { name: /Tắt/ }));
    expect(screen.queryByLabelText(/mất khoảng bao nhiêu phút/)).toBeNull();
    setAiSetting.mockResolvedValue(feature({ key: 'stock_mode', selected: 'off', saved: true }));
    fireEvent.click(screen.getByRole('button', { name: 'Lưu lựa chọn' }));
    await waitFor(() => expect(setAiSetting).toHaveBeenCalledWith('stock_mode', 'off', undefined));
  });
});
