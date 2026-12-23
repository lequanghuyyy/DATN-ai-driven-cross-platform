import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ListingReviewPanel } from './ListingReviewPanel';
import { fixtureGroup, fixturePage, fixturePort, fixtureSession, fixtureShop } from './listing-review.test-fixtures';
import { ReviewError, type ListingReviewPort } from './listing-review.types';
import { HIGH_RECOMMENDATIONS_ENABLED, assertPage, safeImagePath, vietnamWindow } from './listing-review.adapter';
import { AISectionTabs } from '../components/AISectionTabs';

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  window.history.replaceState(null, '', '/ai');
});
function restore() {
  window.history.replaceState(null, '', '/ai?section=listing-review&reviewShop=test-shop&reviewSession=session-test');
}
async function ready(port: ListingReviewPort = fixturePort()) {
  restore();
  render(<ListingReviewPanel port={port} />);
  await screen.findByRole('region', { name: 'Nhóm biến thể' });
  return port;
}
async function edit() {
  fireEvent.click(screen.getByRole('button', { name: 'Xem và đối chiếu Áo navy size M' }));
  return screen.getByRole('dialog');
}

describe('AI03-16 isolated review UI', () => {
  it('supports an explicitly unavailable port without manufacturing counts or scanning', () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch');
    render(<ListingReviewPanel port={null} />);
    expect(screen.getByRole('button', { name: 'Quét các kênh' })).toBeDisabled();
    expect(screen.getByText('Quét các kênh chưa sẵn sàng')).toBeInTheDocument();
    expect(fetchSpy).not.toHaveBeenCalled();
    fetchSpy.mockRestore();
    expect(HIGH_RECOMMENDATIONS_ENABLED).toBe(false);
  });
  it('shows loading and never starts a scan automatically', () => {
    const port = fixturePort();
    port.shops = () => new Promise(() => {});
    port.start = vi.fn();
    render(<ListingReviewPanel port={port} />);
    expect(screen.getByRole('status')).toHaveTextContent('Đang tải');
    expect(port.start).not.toHaveBeenCalled();
  });
  it('shows service failure without raw errors', async () => {
    const port = fixturePort();
    port.shops = async () => {
      throw new Error('SECRET_CREDENTIAL');
    };
    render(<ListingReviewPanel port={port} />);
    expect(await screen.findByRole('alert')).toHaveTextContent('Dịch vụ đối chiếu chưa sẵn sàng');
    expect(screen.queryByText('SECRET_CREDENTIAL')).not.toBeInTheDocument();
  });
  it('restores session from URL, keeps large IDs and distinct sellers, shows partial coverage', async () => {
    const port = fixturePort();
    port.start = vi.fn();
    await ready(port);
    expect(screen.getByText('4 nhóm biến thể · 7 bản đăng')).toBeInTheDocument();
    expect(screen.getByText('9 trang', { exact: false })).toBeInTheDocument();
    expect(screen.getByText('Chưa đọc đủ dữ liệu')).toBeInTheDocument();
    const dialog = await edit();
    expect(within(dialog).queryByText('900719925474099312345')).not.toBeInTheDocument();
    expect(within(dialog).queryByRole('img')).not.toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole('button', { name: /^Đóng$/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Xem và đối chiếu Listing nháp thiếu kích cỡ' }));
    const draftDialog = screen.getByRole('dialog');
    expect(within(draftDialog).queryByText('9999999999999999901')).not.toBeInTheDocument();
    expect(within(draftDialog).getByText('Bản nháp')).toBeInTheDocument();
    expect(within(draftDialog).getByRole('button', { name: 'Lưu quyết định đã xác nhận' })).toBeDisabled();
    expect(port.start).not.toHaveBeenCalled();
  });
  it('requires explicit target and confirmation; sends revision, fingerprints and high=false', async () => {
    const port = fixturePort();
    port.decide = vi.fn(port.decide);
    await ready(port);
    const dialog = await edit();
    const save = within(dialog).getByRole('button', {
      name: 'Lưu quyết định đã xác nhận',
    });
    expect(save).toBeDisabled();
    expect(within(dialog).getByRole('radio', { name: /Core áo navy L/ })).toBeDisabled();
    expect(within(dialog).queryByText(/cosine: 0.910/)).not.toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole('radio', { name: /Core áo navy M/ }));
    expect(save).toBeDisabled();
    fireEvent.click(within(dialog).getByRole('checkbox', { name: /Tôi đã kiểm tra/ }));
    fireEvent.click(save);
    await waitFor(() => expect(port.decide).toHaveBeenCalledTimes(1));
    expect(vi.mocked(port.decide).mock.calls[0]?.[0]).toMatchObject({
      shopId: fixtureShop.id,
      sessionId: fixtureSession.id,
      revision: fixtureSession.revision,
      target: { id: 'core-m', candidateId: 'candidate-a', setId: 'set-a' },
      members: [
        { snapshotId: 'snapshot-a', fingerprint: 'fingerprint-a' },
        { snapshotId: 'snapshot-b', fingerprint: 'fingerprint-b' },
      ],
      approval: 'catalog_only',
      high: false,
    });
  });
  it('uses manual target binding after searching Core', async () => {
    const port = fixturePort();
    port.decide = vi.fn(port.decide);
    await ready(port);
    const dialog = await edit();
    fireEvent.change(within(dialog).getByLabelText('Tìm SKU OctoFlow thủ công'), {
      target: { value: 'CORE-M' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Tìm SKU' }));
    await waitFor(() => expect(within(dialog).getByRole('button', { name: 'Tìm SKU' })).toBeEnabled());
    fireEvent.click(within(dialog).getByRole('radio', { name: /Core áo navy M/ }));
    fireEvent.click(within(dialog).getByRole('checkbox', { name: /Tôi đã kiểm tra/ }));
    fireEvent.click(
      within(dialog).getByRole('button', {
        name: 'Lưu quyết định đã xác nhận',
      }),
    );
    await waitFor(() => expect(port.decide).toHaveBeenCalled());
    expect(vi.mocked(port.decide).mock.calls[0]?.[0].target).toMatchObject({
      candidateId: null,
      setId: null,
    });
  });
  it.each(['create', 'skip', 'split'] as const)('supports confirmed %s without catalog commit', async (action) => {
    const port = fixturePort();
    port.decide = vi.fn(port.decide);
    await ready(port);
    const dialog = await edit();
    fireEvent.change(within(dialog).getByLabelText('Quyết định'), {
      target: { value: action },
    });
    if (action === 'create')
      fireEvent.change(within(dialog).getByLabelText('SKU OctoFlow đề xuất'), {
        target: { value: 'NEW-M' },
      });
    if (action === 'split') fireEvent.click(within(dialog).getByRole('checkbox', { name: /Áo thun xanh navy/ }));
    fireEvent.click(within(dialog).getByRole('checkbox', { name: /Tôi đã kiểm tra/ }));
    fireEvent.click(
      within(dialog).getByRole('button', {
        name: 'Lưu quyết định đã xác nhận',
      }),
    );
    await waitFor(() => expect(port.decide).toHaveBeenCalled());
    expect(vi.mocked(port.decide).mock.calls[0]?.[0]).toMatchObject({
      action,
      target: null,
      approval: 'catalog_only',
    });
  });
  it('does not preselect or allow batch conflict, previews exact explicit IDs', async () => {
    const port = fixturePort();
    port.approve = vi.fn(port.approve);
    await ready(port);
    const pick = screen.getByRole('checkbox', {
      name: 'Chọn nhóm Áo navy size M',
    });
    expect(pick).not.toBeChecked();
    expect(
      screen.getByRole('checkbox', {
        name: 'Chọn nhóm Cùng mã nhưng khác màu',
      }),
    ).toBeDisabled();
    fireEvent.click(pick);
    fireEvent.click(screen.getByRole('button', { name: 'Xem trước lô duyệt (1)' }));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText('Áo navy size M')).toBeInTheDocument();
    const approve = within(dialog).getByRole('button', {
      name: 'Xác nhận duyệt quyết định',
    });
    expect(approve).toBeDisabled();
    fireEvent.click(within(dialog).getByRole('checkbox'));
    fireEvent.click(approve);
    await waitFor(() => expect(port.approve).toHaveBeenCalled());
    expect(vi.mocked(port.approve).mock.calls[0]?.[1]).toMatchObject({
      groupIds: ['group-test'],
      digest: 'fixture-digest',
    });
  });
  it('rejects a preview that expands the selected IDs', async () => {
    const port = fixturePort();
    port.preview = async () => ({
      sessionId: fixtureSession.id,
      revision: fixtureSession.revision,
      groupIds: ['group-test', 'hidden-group'],
      digest: 'bad',
      expiresAt: '2099-01-01T00:00:00Z',
      changes: [],
      blockers: [],
    });
    await ready(port);
    fireEvent.click(screen.getByRole('checkbox', { name: 'Chọn nhóm Áo navy size M' }));
    fireEvent.click(screen.getByRole('button', { name: 'Xem trước lô duyệt (1)' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Dữ liệu hoặc kết nối đã thay đổi');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });
  it.each(['expired', 'blocked'] as const)('does not approve a %s preview', async (state) => {
    const port = fixturePort();
    const original = port.preview;
    port.preview = async (...args) => ({
      ...(await original(...args)),
      ...(state === 'expired' ? { expiresAt: '2000-01-01T00:00:00Z' } : { blockers: ['MAPPING_SCHEMA_LIMIT'] }),
    });
    port.approve = vi.fn(port.approve);
    await ready(port);
    fireEvent.click(screen.getByRole('checkbox', { name: 'Chọn nhóm Áo navy size M' }));
    fireEvent.click(screen.getByRole('button', { name: 'Xem trước lô duyệt (1)' }));
    if (state === 'expired')
      expect(await screen.findByRole('alert')).toHaveTextContent('Dữ liệu hoặc kết nối đã thay đổi');
    else {
      const dialog = await screen.findByRole('dialog');
      fireEvent.click(within(dialog).getByRole('checkbox'));
      expect(
        within(dialog).getByRole('button', {
          name: 'Xác nhận duyệt quyết định',
        }),
      ).toBeDisabled();
    }
    expect(port.approve).not.toHaveBeenCalled();
  });
  it('discards all decision controls when permission is revoked during save', async () => {
    const port = fixturePort();
    port.decide = vi.fn(async () => {
      throw new ReviewError('permission');
    });
    await ready(port);
    const dialog = await edit();
    fireEvent.click(within(dialog).getByRole('radio', { name: /Core áo navy M/ }));
    fireEvent.click(within(dialog).getByRole('checkbox', { name: /Tôi đã kiểm tra/ }));
    fireEvent.click(
      within(dialog).getByRole('button', {
        name: 'Lưu quyết định đã xác nhận',
      }),
    );
    expect(await screen.findByRole('alert')).toHaveTextContent('không còn quyền');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(screen.queryByRole('region', { name: 'Nhóm biến thể' })).not.toBeInTheDocument();
    expect(port.decide).toHaveBeenCalledTimes(1);
  });
  it('ignores a late response for an abandoned session', async () => {
    const port = fixturePort();
    let resolveSession: (session: typeof fixtureSession) => void = () => {};
    port.session = vi.fn(
      () =>
        new Promise<typeof fixtureSession>((resolve) => {
          resolveSession = resolve;
        }),
    );
    restore();
    render(<ListingReviewPanel port={port} />);
    await waitFor(() => expect(port.session).toHaveBeenCalled());
    fireEvent.click(screen.getByRole('button', { name: 'Về chọn kênh và lịch sử' }));
    resolveSession(fixtureSession);
    await screen.findByRole('tab', { name: 'Lịch sử quét' });
    expect(screen.queryByRole('region', { name: 'Nhóm biến thể' })).not.toBeInTheDocument();
  });
  it('disables writes for read-only membership', async () => {
    const port = fixturePort();
    port.shops = async () => [{ ...fixtureShop, canManage: false }];
    await ready(port);
    expect(screen.getByRole('button', { name: 'Hủy phiên' })).toBeDisabled();
    await edit();
    expect(screen.getByRole('button', { name: 'Lưu quyết định đã xác nhận' })).toBeDisabled();
  });
  it.each(['permission', 'stale', 'failed'] as const)('fails closed on %s when loading groups', async (code) => {
    const port = fixturePort();
    port.groups = async () => {
      throw new ReviewError(code);
    };
    restore();
    render(<ListingReviewPanel port={port} />);
    expect(await screen.findByRole('alert')).toHaveTextContent(messagesForTest[code]);
    expect(screen.queryByRole('region', { name: 'Nhóm biến thể' })).not.toBeInTheDocument();
  });
  it('rejects cross-shop session and mismatched revision', async () => {
    const port = fixturePort();
    port.session = async () => ({ ...fixtureSession, shopId: 'another-shop' });
    restore();
    render(<ListingReviewPanel port={port} />);
    expect(await screen.findByRole('alert')).toHaveTextContent('không còn quyền');
    expect(screen.queryByText(/9007199254740993123/)).not.toBeInTheDocument();
    expect(() =>
      assertPage(
        {
          shopId: fixtureShop.id,
          sessionId: fixtureSession.id,
          revision: 'new',
        },
        fixturePage,
      ),
    ).toThrow(ReviewError);
  });
  it('shows empty Core/catalog with create-product link, empty filters never create data', async () => {
    const port = fixturePort();
    port.session = async () => ({
      ...fixtureSession,
      coreEmpty: true,
      catalogEmpty: true,
    });
    port.groups = async () => ({
      ...fixturePage,
      groups: [],
      totalGroups: '0',
      totalListings: '0',
    });
    await ready(port);
    expect(screen.getByRole('link', { name: 'Tạo sản phẩm đầu tiên' })).toHaveAttribute('href', '/products');
    expect(screen.getByText(/Không có nhóm phù hợp/)).toBeInTheDocument();
  });
  it('passes search, filter and pagination to the typed port', async () => {
    const port = fixturePort();
    port.groups = vi.fn(port.groups);
    await ready(port);
    fireEvent.click(screen.getByRole('button', { name: 'Trang sau' }));
    await waitFor(() => expect(vi.mocked(port.groups).mock.calls.at(-1)?.[1].page).toBe(2));
    await screen.findByRole('region', { name: 'Nhóm biến thể' });
    fireEvent.change(screen.getByLabelText('Trạng thái nhóm'), {
      target: { value: 'conflict' },
    });
    await waitFor(() =>
      expect(vi.mocked(port.groups).mock.calls.at(-1)?.[1]).toMatchObject({
        page: 1,
        status: 'conflict',
      }),
    );
  });
  it('selects the single authorized shop and scans products without dates', async () => {
    const port=fixturePort();port.start=vi.fn(port.start);
    render(<ListingReviewPanel port={port}/>);
    await screen.findByRole('tab', {name:'Quét sản phẩm'});
    expect(screen.queryByText('Gian hàng OctoFlow: Shop kiểm thử')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Gian hàng OctoFlow')).not.toBeInTheDocument();
    await screen.findByRole('tab',{name:'Lịch sử quét'});
    expect(screen.queryByLabelText('Đọc đơn từ (giờ Việt Nam)')).not.toBeInTheDocument();
    expect(screen.getByRole('checkbox',{name:/Tiki/})).toBeDisabled();
    fireEvent.click(screen.getByRole('checkbox',{name:/Lazada B/}));
    expect(port.start).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button',{name:'Quét các kênh'}));
    await waitFor(()=>expect(port.start).toHaveBeenCalled());
    const input=vi.mocked(port.start).mock.calls[0]?.[0];
    expect(input).toMatchObject({shopId:fixtureShop.id,channelIds:['channel-b']});
    expect(input).not.toHaveProperty('ordersFrom');expect(input).not.toHaveProperty('ordersTo');
  });
  it('selects every history page, confirms once and retains protected sessions', async () => {
    const port = fixturePort();
    let rows = ['one','two','three'].map(id => ({...fixtureSession,id}));
    port.history = async (_,after) => ({
      sessions: after ? rows.slice(2) : rows.slice(0,2),
      next: !after && rows.length > 2 ? 'cursor' : null,
    });
    port.removeHistory = vi.fn(async ({sessionId}: {sessionId:string}) => {
      if (sessionId === 'two') throw new ReviewError('history_protected');
      rows = rows.filter(row => row.id !== sessionId);
    });
    render(<ListingReviewPanel port={port}/>);
    fireEvent.click(await screen.findByRole('tab',{name:'Lịch sử quét'}));
    fireEvent.click(await screen.findByLabelText('Chọn cả trang'));
    expect(screen.getByText('Xóa 2 phiên')).toBeEnabled();
    fireEvent.click(screen.getByRole('button',{name:'Chọn tất cả các trang'}));
    fireEvent.click(await screen.findByText('Xóa 3 phiên'));
    expect(port.removeHistory).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText('Xác nhận xóa 3 phiên'));
    await screen.findByText(/Đã xóa 2 \/ 3 phiên.*Giữ lại 1 phiên/);
    expect(port.removeHistory).toHaveBeenCalledTimes(3);
    expect(rows.map(row=>row.id)).toEqual(['two']);
    await waitFor(()=>expect(screen.getAllByText('Mở phiên')).toHaveLength(1));
  });
  it('can deselect one scan and dismiss the bulk confirmation without deleting', async () => {
    const port=fixturePort();
    port.history=async()=>({sessions:['one','two','three'].map(id=>({...fixtureSession,id})),next:null});
    port.removeHistory=vi.fn();
    render(<ListingReviewPanel port={port}/>);
    fireEvent.click(await screen.findByRole('tab',{name:'Lịch sử quét'}));
    fireEvent.click(await screen.findByLabelText('Chọn tất cả'));
    fireEvent.click(screen.getAllByLabelText(/Chọn phiên quét/)[0]!);
    expect(screen.getByLabelText('Chọn tất cả')).toBePartiallyChecked();
    fireEvent.click(screen.getByText('Xóa 2 phiên'));
    fireEvent.click(screen.getByText('Giữ lại'));
    fireEvent.click(screen.getByText('Bỏ chọn'));
    expect(screen.queryByText('Xóa 2 phiên')).toBeNull();
    expect(port.removeHistory).not.toHaveBeenCalled();
  });
  it('removes a scan from shop history only after confirmation', async () => {
    const port = fixturePort();
    let sessions = [{...fixtureSession,canManage:true,channelIds:['channel-b']}];
    port.history = async () => ({sessions, next:null});
    port.removeHistory = vi.fn(async () => { sessions = []; });
    render(<ListingReviewPanel port={port}/>);
    fireEvent.click(await screen.findByRole('tab',{name:'Lịch sử quét'}));
    fireEvent.click(await screen.findByRole('button',{name:/Xóa phiên quét/}));
    fireEvent.click(screen.getByText('Giữ lại'));
    expect(port.removeHistory).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button',{name:/Xóa phiên quét/}));
    fireEvent.click(screen.getByText('Xác nhận xóa'));
    await screen.findByText(/Chưa có phiên quét trong trang/);
    expect(port.removeHistory).toHaveBeenCalledWith({shopId:fixtureShop.id,sessionId:fixtureSession.id,revision:fixtureSession.revision}, expect.any(String),expect.any(AbortSignal));
  });
  it('offers the overlapping open scan before create and never cancels it implicitly', async () => {
    const port = fixturePort();
    port.history = async () => ({ sessions: [{ ...fixtureSession, channelIds: ['channel-b'] }], next: null });
    port.start = vi.fn(port.start);
    port.command = vi.fn(port.command);
    render(<ListingReviewPanel port={port} />);
    await screen.findByRole('tab', { name: 'Lịch sử quét' });
    fireEvent.click(screen.getByRole('checkbox', { name: /Lazada B/ }));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Quét lại và đối chiếu' })).toBeEnabled());
    expect(port.start).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: /Xem sản phẩm đã quét/ }));
    await screen.findByRole('region', { name: 'Nhóm biến thể' });
    expect(port.start).not.toHaveBeenCalled();
    expect(port.command).not.toHaveBeenCalled();
  });
  it('polls a newly created scan before its worker starts', async () => {
    const port=fixturePort();
    port.session=vi.fn(async()=>({...fixtureSession,status:'CREATED' as const,progress:[]}));
    restore();
    render(<ListingReviewPanel port={port}/>);
    await waitFor(()=>expect(screen.getByRole('button',{name:'Cập nhật tiến độ'})).toBeEnabled());
    const timer=vi.spyOn(window,'setInterval');
    try {
      fireEvent.click(screen.getByRole('button',{name:'Cập nhật tiến độ'}));
      await waitFor(()=>expect(timer.mock.calls.some(call=>call[1]===10000)).toBe(true));
      const before=vi.mocked(port.session).mock.calls.length;
      const callback=timer.mock.calls.find(call=>call[1]===10000)?.[0];
      if(typeof callback!=='function')throw new Error('missing polling callback');
      await act(async()=>{callback();});
      expect(vi.mocked(port.session).mock.calls.length).toBe(before+1);
    } finally {
      timer.mockRestore();
    }
  });
  it('opens history only through its tab and supports keyboard switching', async () => {
    const port=fixturePort();
    render(<ListingReviewPanel port={port}/>);
    const tab=await screen.findByRole('tab',{name:'Lịch sử quét'});
    expect(screen.queryByRole('heading',{name:'Lịch sử quét'})).not.toBeInTheDocument();
    fireEvent.click(tab);
    expect(screen.getByRole('heading',{name:'Lịch sử quét'})).toBeInTheDocument();
    expect(screen.queryByRole('button',{name:'Quét các kênh'})).not.toBeInTheDocument();
    fireEvent.keyDown(tab,{key:'ArrowLeft'});
    expect(screen.getByRole('tab',{name:'Quét sản phẩm'})).toHaveAttribute('aria-selected','true');
  });
  it.each([false,true])('rescans overlapping accounts only after confirmation and stops on cancel failure (%s)', async (fail) => {
    const port=fixturePort();
    port.history=async()=>({sessions:[{...fixtureSession,channelIds:['channel-b']}],next:null});
    const actions:string[]=[];
    port.command=vi.fn(async()=>{actions.push('cancel');if(fail)throw new ReviewError('stale');return {...fixtureSession,status:'CANCELLED' as const};});
    port.start=vi.fn(async()=>{actions.push('scan');return {...fixtureSession,status:'SCANNING' as const};});
    render(<ListingReviewPanel port={port}/>);
    await screen.findByRole('tab',{name:'Quét sản phẩm'});
    fireEvent.click(screen.getByRole('checkbox',{name:/Lazada B/}));
    fireEvent.click(screen.getByRole('button',{name:'Quét lại và đối chiếu'}));
    await screen.findByRole('dialog',{name:'Quét lại sản phẩm mới nhất?'});
    expect(port.command).not.toHaveBeenCalled();
    expect(port.start).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button',{name:'Giữ kết quả cũ'}));
    expect(port.command).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button',{name:'Quét lại và đối chiếu'}));
    fireEvent.click(screen.getByRole('button',{name:'Xác nhận quét lại'}));
    await waitFor(()=>expect(actions).toEqual(fail?['cancel']:['cancel','scan']));
    expect(vi.mocked(port.command).mock.calls[0]?.slice(0,2)).toEqual([
      {shopId:fixtureShop.id,sessionId:fixtureSession.id,revision:fixtureSession.revision},'cancel'
    ]);
  });
  it('recovers an active-scan race through history without showing the stale-review error', async () => {
    const port = fixturePort();
    let conflict = false;
    port.history = async () => ({ sessions: conflict ? [{ ...fixtureSession, channelIds: ['channel-b'] }] : [], next: null });
    port.start = vi.fn(async () => { conflict = true; throw new ReviewError('active_session'); });
    port.command = vi.fn(port.command);
    render(<ListingReviewPanel port={port} />);
    await screen.findByRole('tab', { name: 'Lịch sử quét' });
    fireEvent.click(screen.getByRole('checkbox', { name: /Lazada B/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Quét các kênh' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Tài khoản đã có lượt quét đang mở');
    fireEvent.click(await screen.findByRole('button', { name: /Xem sản phẩm đã quét/ }));
    await screen.findByRole('region', { name: 'Nhóm biến thể' });
    expect(screen.queryByText(/Dữ liệu hoặc kết nối đã thay đổi/)).not.toBeInTheDocument();
    expect(port.start).toHaveBeenCalledTimes(1);
    expect(port.command).not.toHaveBeenCalled();
  });
  it('opens complete catalog from a legacy session blocked on orders',async()=>{
    const port=fixturePort();port.session=async()=>({...fixtureSession,status:'BLOCKED'});
    await ready(port);
    expect(screen.getByRole('region',{name:'Nhóm biến thể'})).toBeInTheDocument();
  });
  it('can resume paused session and cancel only after confirmation', async () => {
    const port = fixturePort();
    port.session = async () => ({ ...fixtureSession, status: 'PAUSED' });
    port.command = vi.fn(port.command);
    restore();
    render(<ListingReviewPanel port={port} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Tiếp tục phiên' }));
    await waitFor(() =>
      expect(port.command).toHaveBeenCalledWith(
        expect.objectContaining({ revision: fixtureSession.revision }),
        'resume',
        expect.any(String),
        expect.any(AbortSignal),
      ),
    );
    await waitFor(() => expect(screen.getByRole('button', { name: 'Hủy phiên' })).toBeEnabled());
    fireEvent.click(screen.getByRole('button', { name: 'Hủy phiên' }));
    expect(port.command).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole('button', { name: 'Xác nhận hủy phiên' }));
    await waitFor(() => expect(port.command).toHaveBeenCalledTimes(2));
  });
  it.each(['revoked', 'stale', 'revision', 'cancelled'] as const)(
    'invalidates the open cancellation after polling reports %s without sending a command',
    async (change) => {
      vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
      const port = fixturePort();
      let current = { ...fixtureSession, status: 'SCANNING' as typeof fixtureSession.status };
      port.session = vi.fn(async () => ({ ...current }));
      port.command = vi.fn(port.command);
      restore();
      render(<ListingReviewPanel port={port} />);
      await waitFor(() => expect(screen.getByRole('button', { name: 'Hủy phiên' })).toBeEnabled());
      fireEvent.click(screen.getByRole('button', { name: 'Hủy phiên' }));
      const oldConfirm = screen.getByRole('button', { name: 'Xác nhận hủy phiên' });
      expect(oldConfirm).toBeEnabled();
      expect(port.command).not.toHaveBeenCalled();
      if (change === 'revoked') current = { ...current, canManage: false };
      if (change === 'stale') current = { ...current, stale: true };
      if (change === 'revision') current = { ...current, revision: 'new-revision' };
      if (change === 'cancelled') current = { ...current, status: 'CANCELLED' };
      await act(async () => {
        await vi.advanceTimersByTimeAsync(10000);
      });
      expect(port.session).toHaveBeenCalledTimes(2);
      expect(screen.queryByRole('dialog', { name: 'Hủy phiên quét?' })).not.toBeInTheDocument();
      fireEvent.click(oldConfirm);
      expect(port.command).not.toHaveBeenCalled();
      if (change === 'revoked' || change === 'stale') {
        expect(screen.getByRole('button', { name: 'Hủy phiên' })).toBeDisabled();
      }
      if (change === 'cancelled') expect(screen.queryByRole('button', { name: 'Hủy phiên' })).not.toBeInTheDocument();
      if (change === 'revision') {
        expect(screen.getByRole('button', { name: 'Hủy phiên' })).toBeEnabled();
        expect(screen.queryByRole('button', { name: 'Xác nhận hủy phiên' })).not.toBeInTheDocument();
      }
    },
  );
  it('closes cancellation while a poll is loading and does not restore old confirmation after a read error', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
    const port = fixturePort();
    let rejectPoll: (error: Error) => void = () => {};
    port.session = vi
      .fn()
      .mockResolvedValueOnce({ ...fixtureSession, status: 'SCANNING' })
      .mockImplementation(
        () =>
          new Promise((_resolve, reject) => {
            rejectPoll = reject;
          }),
      );
    port.command = vi.fn(port.command);
    restore();
    render(<ListingReviewPanel port={port} />);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Hủy phiên' })).toBeEnabled());
    fireEvent.click(screen.getByRole('button', { name: 'Hủy phiên' }));
    const oldConfirm = screen.getByRole('button', { name: 'Xác nhận hủy phiên' });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10000);
    });
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Hủy phiên' })).toBeDisabled();
    fireEvent.click(oldConfirm);
    await act(async () => {
      rejectPoll(new ReviewError('failed'));
    });
    expect(screen.getByRole('alert')).toHaveTextContent('Không tải được dữ liệu');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(port.command).not.toHaveBeenCalled();
  });
  it('sends exactly one cancellation for the confirmed session and revision', async () => {
    const port = fixturePort();
    port.session = async () => ({ ...fixtureSession, status: 'SCANNING' });
    let finishCancel: (session: typeof fixtureSession) => void = () => {};
    port.command = vi.fn(
      () =>
        new Promise<typeof fixtureSession>((resolve) => {
          finishCancel = resolve;
        }),
    );
    restore();
    render(<ListingReviewPanel port={port} />);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Hủy phiên' })).toBeEnabled());
    fireEvent.click(screen.getByRole('button', { name: 'Hủy phiên' }));
    expect(port.command).not.toHaveBeenCalled();
    const confirm = screen.getByRole('button', { name: 'Xác nhận hủy phiên' });
    fireEvent.click(confirm);
    fireEvent.click(confirm);
    expect(port.command).toHaveBeenCalledTimes(1);
    expect(port.command).toHaveBeenCalledWith(
      { shopId: fixtureShop.id, sessionId: fixtureSession.id, revision: fixtureSession.revision },
      'cancel',
      expect.any(String),
      expect.any(AbortSignal),
    );
    await act(async () => {
      finishCancel({ ...fixtureSession, status: 'CANCELLED' });
    });
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(port.command).toHaveBeenCalledTimes(1);
  });
  it('retries the session scope ID rather than confusing it with the connection ID', async () => {
    const port = fixturePort();
    port.retrySource = vi.fn(port.retrySource);
    await ready(port);
    fireEvent.click(screen.getByRole('button', { name: 'Thử lại Lazada A' }));
    await waitFor(() =>
      expect(port.retrySource).toHaveBeenCalledWith(
        expect.objectContaining({ revision: fixtureSession.revision }),
        'scope-a',
        expect.any(String),
        expect.any(AbortSignal),
      ),
    );
  });
  it('supports keyboard tab selection', () => {
    const change = vi.fn();
    render(<AISectionTabs value="recommendations" onChange={change} />);
    fireEvent.keyDown(screen.getByRole('tab', { name: 'Dự báo' }), {
      key: 'ArrowRight',
    });
    expect(change).toHaveBeenCalledWith('listing-review');
    expect(screen.getByRole('tab', { name: 'Đối chiếu sản phẩm' })).toHaveFocus();
  });
});
const messagesForTest = {
  permission: 'không còn quyền',
  stale: 'Dữ liệu hoặc kết nối đã thay đổi',
  failed: 'Không tải được dữ liệu',
};

describe('review boundary adapters', () => {
  it('uses Vietnam timezone independent of machine timezone and rejects invalid dates/windows', () => {
    expect(vietnamWindow('2026-12-01T00:00', '2026-12-02T00:00')).toEqual({
      ordersFrom: '2026-11-30T17:00:00.000Z',
      ordersTo: '2026-12-01T17:00:00.000Z',
    });
    for (const [from, to] of [
      ['2026-02-30T00:00', '2026-03-02T00:00'],
      ['2026-12-02T00:00', '2026-12-01T00:00'],
      ['', ''],
      ['2024-01-01T00:00', '2026-01-01T00:00'],
      ['2099-01-01T00:00', '2099-01-02T00:00'],
    ])
      expect(() => vietnamWindow(from!, to!)).toThrow();
  });
  it('does not request arbitrary remote image URLs', () => {
    for (const path of [
      'https://example.com/img.jpg',
      '//example.com/img.jpg',
      '/assets/../secret.png',
      'javascript:alert(1)',
      '/api/v1/unknown-image',
    ])
      expect(safeImagePath(path)).toBeNull();
    expect(safeImagePath('/assets/controlled-hash.png')).toBe('/assets/controlled-hash.png');
    expect(fixtureGroup.listings[0]?.variantId).toBe('900719925474099312346');
  });
});
