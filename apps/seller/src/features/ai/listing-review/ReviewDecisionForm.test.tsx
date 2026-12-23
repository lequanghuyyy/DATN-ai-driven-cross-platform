import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { ReviewDecisionForm } from './ReviewDecisionForm';
import { fixtureGroup, fixtureShop } from './listing-review.test-fixtures';
import { wireChoice, wireId } from './listing-review.wire-fixtures';
import type { Candidate, ReviewGroup, WireDecisionDraft } from './listing-review.types';

afterEach(cleanup);
function group(): ReviewGroup {
  const data = structuredClone(fixtureGroup);
  data.listings = data.listings.map((row, index) => ({ ...row, snapshotId: wireId(31 + index) }));
  data.candidates = [
    {
      ...data.candidates[0]!,
      id: wireId(51),
      setId: wireId(50),
      sourceId: wireId(31),
      targetId: wireId(32),
      targetKind: 'snapshot',
    },
  ];
  return data;
}
function show(data = group(), search = vi.fn(async (): Promise<Candidate[]> => [])) {
  const save = vi.fn(async (_draft: WireDecisionDraft) => {});
  render(
    <ReviewDecisionForm
      group={data}
      sources={fixtureShop.sources}
      disabled={false}
      search={search}
      save={save}
      close={vi.fn()}
    />,
  );
  return { save, dialog: screen.getByRole('dialog') };
}
function confirm() {
  fireEvent.click(screen.getByRole('checkbox', { name: /Tôi đã kiểm tra sản phẩm/ }));
}
it('stages create with seller-selected metadata source and family key; does not invent metadata fields', async () => {
  const { save } = show();
  fireEvent.change(screen.getByLabelText('Quyết định nhóm 1'), { target: { value: 'create' } });
  fireEvent.change(screen.getByLabelText('Dùng tên và mã từ nhóm 1'), { target: { value: wireId(32) } });
  fireEvent.click(screen.getByText('Gộp các biến thể vào cùng sản phẩm'));
  fireEvent.change(screen.getByLabelText('Mã nhóm sản phẩm mới 1'), { target: { value: 'seller-family' } });
  expect(screen.getByLabelText('Tên nội bộ nhóm 1')).toHaveValue('');
  expect(screen.getByLabelText('SKU nội bộ nhóm 1')).toHaveValue('');
  fireEvent.click(screen.getByRole('checkbox', { name: /mỗi bản đăng là một biến thể bán lẻ/ }));
  confirm();
  fireEvent.click(screen.getByRole('button', { name: 'Lưu lựa chọn' }));
  await waitFor(() => expect(save).toHaveBeenCalledTimes(1));
  expect(save.mock.calls[0]?.[0]).toMatchObject({
    action: 'create',
    supersedes_ids: [],
    choices: [
      {
        kind: 'create',
        target: null,
        candidate_id: null,
        batch_id: null,
        metadata_source_id: wireId(32),
        new_family_key: 'seller-family',
        unit_listing_confirmed: true,
      },
    ],
  });
  expect(save.mock.calls[0]?.[0].choices[0]).not.toHaveProperty('metadata_override');
});
it('sends only edited create metadata and never trims or uppercases an invalid SKU', async () => {
  const { save } = show();
  fireEvent.change(screen.getByLabelText('Quyết định nhóm 1'), { target: { value: 'create' } });
  fireEvent.change(screen.getByLabelText('Tên nội bộ nhóm 1'), { target: { value: 'Tên nội bộ do người bán chọn' } });
  fireEvent.change(screen.getByLabelText('SKU nội bộ nhóm 1'), { target: { value: ' lower ' } });
  expect(screen.getByLabelText('SKU nội bộ nhóm 1')).toHaveValue(' lower ');
  expect(screen.getByRole('checkbox', { name: /Tôi đã kiểm tra sản phẩm/ })).toBeDisabled();
  fireEvent.change(screen.getByLabelText('SKU nội bộ nhóm 1'), { target: { value: 'SELLER-NEW-M' } });
  fireEvent.click(screen.getByRole('checkbox', { name: /mỗi bản đăng là một biến thể bán lẻ/ }));
  confirm();
  fireEvent.click(screen.getByRole('button', { name: 'Lưu lựa chọn' }));
  await waitFor(() => expect(save).toHaveBeenCalled());
  expect(save.mock.calls[0]?.[0].choices[0]?.metadata_override).toEqual({
    name: 'Tên nội bộ do người bán chọn',
    sku: 'SELLER-NEW-M',
  });
});
it('omits cleared overrides and strips them when changing create to match or skip', async () => {
  const { save } = show();
  fireEvent.change(screen.getByLabelText('Quyết định nhóm 1'), { target: { value: 'create' } });
  fireEvent.change(screen.getByLabelText('SKU nội bộ nhóm 1'), { target: { value: 'ONLY-SKU' } });
  fireEvent.change(screen.getByLabelText('Tên nội bộ nhóm 1'), { target: { value: 'TEMP' } });
  fireEvent.change(screen.getByLabelText('Tên nội bộ nhóm 1'), { target: { value: '' } });
  fireEvent.change(screen.getByLabelText('Quyết định nhóm 1'), { target: { value: 'skip' } });
  confirm();
  fireEvent.click(screen.getByRole('button', { name: 'Lưu lựa chọn' }));
  await waitFor(() => expect(save).toHaveBeenCalled());
  expect(save.mock.calls[0]?.[0].choices[0]).not.toHaveProperty('metadata_override');
});
it('skip remains unlabeled, requires explicit confirmation and editing invalidates that confirmation', async () => {
  const { save } = show();
  fireEvent.change(screen.getByLabelText('Quyết định nhóm 1'), { target: { value: 'skip' } });
  confirm();
  fireEvent.change(screen.getByLabelText('Lý do quyết định (tùy chọn)'), { target: { value: 'Chưa đủ thông tin' } });
  expect(screen.getByRole('button', { name: 'Lưu lựa chọn' })).toBeDisabled();
  confirm();
  fireEvent.click(screen.getByRole('button', { name: 'Lưu lựa chọn' }));
  await waitFor(() => expect(save).toHaveBeenCalled());
  expect(save.mock.calls[0]?.[0]).toMatchObject({
    action: 'skip',
    reason: 'Chưa đủ thông tin',
    choices: [{ kind: 'skip', target: null, unit_listing_confirmed: false }],
  });
  expect(save.mock.calls[0]?.[0]).not.toHaveProperty('label');
});
it('manual Core choice uses null candidate/batch IDs and preserves explicitly added size evidence', async () => {
  const data = group();
  data.candidates = [];
  const manual: Candidate = {
    id: 'manual-core',
    setId: '',
    targetId: wireId(90),
    targetKind: 'core',
    title: 'Core manual',
    sku: 'CORE-EXAMPLE',
    color: 'navy',
    size: 'M',
    rank: 0,
    scores: [],
    reasons: [],
    eligible: true,
    fingerprint: null,
  };
  const { save } = show(
    data,
    vi.fn(async () => [manual]),
  );
  fireEvent.change(screen.getByLabelText('Tìm SKU OctoFlow nhóm 1'), { target: { value: 'CORE-EXAMPLE' } });
  fireEvent.click(screen.getByRole('button', { name: 'Tìm SKU' }));
  fireEvent.click(await screen.findByRole('radio', { name: /Core manual/ }));
  fireEvent.click(screen.getByText('Bổ sung thông tin sản phẩm'));
  fireEvent.change(screen.getByLabelText('Giá trị xác minh nhóm 1'), { target: { value: 'M' } });
  fireEvent.change(screen.getByLabelText('Hệ size nhóm 1'), { target: { value: 'APPAREL' } });
  fireEvent.click(screen.getByRole('button', { name: 'Thêm xác minh đã kiểm tra' }));
  fireEvent.click(screen.getByRole('checkbox', { name: /mỗi bản đăng là một biến thể bán lẻ/ }));
  confirm();
  fireEvent.click(screen.getByRole('button', { name: 'Lưu lựa chọn' }));
  await waitFor(() => expect(save).toHaveBeenCalled());
  expect(save.mock.calls[0]?.[0]).toMatchObject({
    choices: [
      {
        target: { kind: 'core', id: wireId(90) },
        candidate_id: null,
        batch_id: null,
        verifications: [{ snapshot_id: wireId(31), name: 'size', raw: 'M', system: 'APPAREL', size_state: 'verified' }],
      },
    ],
  });
});
function previous() {
  const data = group();
  data.decision = {
    id: wireId(61),
    action: 'match',
    choices: [structuredClone(wireChoice)],
    supersedes_ids: [],
    status: 'DRAFT',
    actor_id: wireId(3),
    approved_by: null,
    session_revision: '1',
    review_revision: '2',
    created_at: '2026-12-12T00:00:00Z',
    repeated: false,
  };
  return data;
}
it('reselection explicitly supersedes the prior decision while preserving its complete source set', async () => {
  const { save } = show(previous());
  confirm();
  fireEvent.click(screen.getByRole('button', { name: 'Lưu lựa chọn' }));
  await waitFor(() => expect(save).toHaveBeenCalled());
  expect(save.mock.calls[0]?.[0]).toMatchObject({
    action: 'reselect',
    supersedes_ids: [wireId(61)],
    choices: [{ members: [wireId(31), wireId(32)] }],
  });
});
it('split cannot duplicate or drop original members and sends explicit replacement choices', async () => {
  const { save } = show(previous());
  fireEvent.click(screen.getByRole('checkbox', { name: /Tách quyết định/ }));
  const first = within(screen.getByRole('group', { name: 'Nhóm 1' }));
  const second = within(screen.getByRole('group', { name: 'Nhóm 2' }));
  fireEvent.change(first.getByLabelText('Quyết định nhóm 1'), { target: { value: 'skip' } });
  fireEvent.change(second.getByLabelText('Quyết định nhóm 2'), { target: { value: 'skip' } });
  fireEvent.click(first.getByRole('checkbox', { name: /Áo thun xanh navy/ }));
  fireEvent.click(second.getByRole('checkbox', { name: /Áo thun xanh navy/ }));
  expect(screen.getByRole('checkbox', { name: /Tôi đã kiểm tra sản phẩm/ })).toBeDisabled();
  fireEvent.click(second.getByRole('checkbox', { name: /Áo thun xanh navy/ }));
  fireEvent.click(second.getByRole('checkbox', { name: /Navy crew neck tee/ }));
  confirm();
  fireEvent.click(screen.getByRole('button', { name: 'Lưu lựa chọn' }));
  await waitFor(() => expect(save).toHaveBeenCalledTimes(1));
  expect(save.mock.calls[0]?.[0]).toMatchObject({
    action: 'split',
    supersedes_ids: [wireId(61)],
    choices: [
      { kind: 'skip', members: [wireId(31)] },
      { kind: 'skip', members: [wireId(32)] },
    ],
  });
});
