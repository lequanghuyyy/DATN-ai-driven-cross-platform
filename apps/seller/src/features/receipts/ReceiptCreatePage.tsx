import { useEffect, useState } from 'react';
import { href, navigate } from '../../app/routes';
import { Button } from '../../components/ui/Button';
import { Card } from '../../components/ui/Card';
import { Input } from '../../components/ui/Input';
import { createReceipt, type CreateItemInput } from '../../api/receipts';
import { listInventory, type InventoryRow } from '../../api/inventory';

interface SelectedItem extends CreateItemInput {
  productName?: string;
  variantInfo?: string;
  currentOnHand?: number;
}

export function ReceiptCreatePage() {
  const [supplierName, setSupplierName] = useState('');
  const [referenceNumber, setReferenceNumber] = useState('');
  const [receiptNumber, setReceiptNumber] = useState('');
  const [note, setNote] = useState('');

  const [items, setItems] = useState<SelectedItem[]>([]);
  const [skuCatalog, setSkuCatalog] = useState<InventoryRow[]>([]);
  const [catalogLoading, setCatalogLoading] = useState(false);

  // New item draft inputs
  const [chosenSku, setChosenSku] = useState('');
  const [expectedQty, setExpectedQty] = useState(1);
  const [unitCost, setUnitCost] = useState('');

  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    void (async () => {
      setCatalogLoading(true);
      try {
        const res = await listInventory({ limit: 100 });
        if (active) setSkuCatalog(res.items);
      } catch {
        // Catalogue lookup is an assistance tool; fallback to free typing if network fails
      } finally {
        if (active) setCatalogLoading(false);
      }
    })();
    return () => {
      active = false;
    };
  }, []);

  const handleAddItem = (e: React.FormEvent) => {
    e.preventDefault();
    const cleanSku = chosenSku.trim().toUpperCase();
    if (!cleanSku) return;
    if (expectedQty <= 0) {
      setErrorMsg('Số lượng dự kiến phải lớn hơn 0');
      return;
    }
    const costText = unitCost.trim();
    const unitCostMinor = costText === '' ? undefined : Number(costText);
    if (unitCostMinor !== undefined && (!/^\d+$/.test(costText) || !Number.isSafeInteger(unitCostMinor) || unitCostMinor < 0)) {
      setErrorMsg('Đơn giá nhập phải là số nguyên VND không âm; có thể để trống nếu chưa rõ.');
      return;
    }

    const matched = skuCatalog.find((c) => c.sku.toUpperCase() === cleanSku);
    const existingIndex = items.findIndex((it) => it.sku.toUpperCase() === cleanSku);

    if (existingIndex >= 0) {
      if (items[existingIndex]?.unit_cost_minor !== unitCostMinor) {
        setErrorMsg('SKU đã có đơn giá khác trong phiếu. Hãy dùng cùng một đơn giá hoặc xóa dòng cũ.');
        return;
      }
      // Consolidate quantity
      setItems((prev) =>
        prev.map((it, idx) =>
          idx === existingIndex ? { ...it, expected_quantity: it.expected_quantity + expectedQty } : it
        )
      );
    } else {
      setItems((prev) => [
        ...prev,
        {
          sku: cleanSku,
          expected_quantity: expectedQty,
          ...(unitCostMinor !== undefined ? { unit_cost_minor: unitCostMinor } : {}),
          productName: matched?.product_name || cleanSku,
          variantInfo: matched ? `${matched.color} · ${matched.size}` : undefined,
          currentOnHand: matched?.on_hand,
        },
      ]);
    }

    setChosenSku('');
    setExpectedQty(1);
    setUnitCost('');
    setErrorMsg(null);
  };

  const handleRemoveItem = (index: number) => {
    setItems((prev) => prev.filter((_, idx) => idx !== index));
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMsg(null);

    const cleanSupplier = supplierName.trim();
    if (!cleanSupplier) {
      setErrorMsg('Vui lòng nhập tên nhà cung cấp.');
      return;
    }
    if (items.length === 0) {
      setErrorMsg('Vui lòng thêm ít nhất một sản phẩm / SKU vào phiếu nhập.');
      return;
    }

    setSubmitting(true);
    const idempotencyKey = crypto.randomUUID();

    try {
      const res = await createReceipt(
        {
          supplier_name: cleanSupplier,
          reference_number: referenceNumber.trim() || undefined,
          receipt_number: receiptNumber.trim() || undefined,
          note: note.trim() || undefined,
          items: items.map((it) => ({
            sku: it.sku,
            expected_quantity: it.expected_quantity,
            ...(it.unit_cost_minor !== undefined ? { unit_cost_minor: it.unit_cost_minor } : {}),
          })),
        },
        idempotencyKey
      );

      navigate(href({ name: 'receipt-detail', id: res.id }));
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Lỗi khi tạo phiếu nhập hàng.');
    } finally {
      setSubmitting(false);
    }
  };

  const totalLines = items.length;
  const totalUnits = items.reduce((acc, it) => acc + it.expected_quantity, 0);

  return (
    <section className="mx-auto flex w-full max-w-[1000px] flex-col gap-6 py-7 sm:gap-7 sm:py-8">
      <header className="relative rounded-lg border border-metric-ink bg-channel-paper p-5 shadow-metric sm:p-7">
        <span aria-hidden="true" className="absolute inset-y-0 left-0 w-1 rounded-l-lg bg-channel-accent" />
        <Button variant="ghost" onClick={() => navigate(href({ name: 'receipts' }))} className="mb-3 self-start">
          ← Danh sách phiếu nhập
        </Button>
        <p className="mb-1 font-body text-caption font-bold uppercase tracking-[0.14em] text-channel-accent">Kho · Nhập hàng</p>
        <h1 className="font-display text-[clamp(2rem,4vw,3rem)] font-bold leading-[1.05] tracking-[-0.035em] text-on-surface">
          Tạo phiếu nhập hàng
        </h1>
        <p className="mt-3 max-w-2xl font-body text-body-sm leading-6 text-graphite">
          Lập phiếu nhập dự kiến từ nhà cung cấp. Tồn kho sẽ không thay đổi cho tới khi hàng đến và được xác nhận thực nhận.
        </p>
      </header>

      {errorMsg ? (
        <div className="rounded-control bg-error-container p-4 font-body text-body-sm text-on-error-container" role="alert">
          <strong>Lỗi:</strong> {errorMsg}
        </div>
      ) : null}

      <form onSubmit={handleSubmit} className="grid gap-6">
        <Card className="grid gap-5 border border-sandstone p-5 sm:p-6">
          <h2 className="font-display text-lg font-bold text-on-surface">Thông tin chứng từ</h2>
          <div className="grid gap-4 sm:grid-cols-2">
            <Input
              label="Tên nhà cung cấp *"
              required
              placeholder="VD: Tổng kho Giày dép An Khánh"
              value={supplierName}
              onChange={(e) => setSupplierName(e.target.value)}
            />
            <Input
              label="Mã tham chiếu / Số hóa đơn (Tùy chọn)"
              placeholder="VD: INV-2026-9988"
              value={referenceNumber}
              onChange={(e) => setReferenceNumber(e.target.value)}
            />
            <Input
              label="Mã phiếu nhập (Tùy chọn - để trống để tự sinh)"
              placeholder="VD: REC-20261012-01"
              value={receiptNumber}
              onChange={(e) => setReceiptNumber(e.target.value)}
            />
            <Input
              label="Ghi chú đợt nhập (Tùy chọn)"
              placeholder="Ghi chú điều kiện giao nhận, vị trí kho…"
              value={note}
              onChange={(e) => setNote(e.target.value)}
            />
          </div>
        </Card>

        <Card className="grid gap-5 border border-sandstone p-5 shadow-metric ring-0 sm:p-6">
          <div className="flex flex-col justify-between gap-2 sm:flex-row sm:items-center">
            <div>
              <h2 className="font-display text-lg font-bold text-on-surface">Danh sách SKU dự kiến nhận</h2>
              <p className="mt-0.5 font-body text-caption text-graphite">
                Chọn SKU từ kho hoặc nhập trực tiếp mã SKU cần nhập.
              </p>
            </div>
            <span className="font-mono text-caption text-graphite">
              {totalLines} SKU · {totalUnits} chiếc dự kiến
            </span>
          </div>

          <div className="rounded-lg border border-sandstone bg-surface-container-low p-4">
            <div className="grid gap-3 sm:grid-cols-[1fr_130px_190px_auto] sm:items-end">
              <div>
                <label className="mb-1 block font-body text-caption font-semibold text-on-surface" htmlFor="sku-select">
                  Mã SKU
                </label>
                <div className="flex gap-2">
                  <input
                    id="sku-select"
                    list="sku-catalog-list"
                    className="min-h-11 w-full rounded-control border border-outline-variant bg-pure-white px-3 font-mono text-sm text-on-surface focus:border-carbon focus:outline-none focus:ring-2 focus:ring-carbon/20"
                    placeholder="Chọn hoặc gõ SKU (VD: SHOE-001-BLK-42)…"
                    value={chosenSku}
                    onChange={(e) => setChosenSku(e.target.value)}
                  />
                  <datalist id="sku-catalog-list">
                    {skuCatalog.map((c) => (
                      <option key={c.sku} value={c.sku}>
                        {c.product_name} ({c.color} · {c.size}) - Tồn kho: {c.on_hand}
                      </option>
                    ))}
                  </datalist>
                </div>
              </div>
              <div>
                <label className="mb-1 block font-body text-caption font-semibold text-on-surface" htmlFor="expected-qty">
                  Số lượng dự kiến
                </label>
                <input
                  id="expected-qty"
                  type="number"
                  min="1"
                  max="1000000"
                  className="min-h-11 w-full rounded-control border border-outline-variant bg-pure-white px-3 font-mono text-sm text-on-surface focus:border-carbon focus:outline-none focus:ring-2 focus:ring-carbon/20"
                  value={expectedQty}
                  onChange={(e) => setExpectedQty(Math.max(1, parseInt(e.target.value) || 1))}
                />
              </div>
              <Input
                label="Đơn giá nhập (VND, tùy chọn)"
                type="number"
                min={0}
                step={1}
                inputMode="numeric"
                value={unitCost}
                onChange={(event) => setUnitCost(event.target.value)}
              />
              <Button type="button" variant="secondary" onClick={handleAddItem} disabled={!chosenSku.trim() || catalogLoading}>
                Thêm SKU
              </Button>
            </div>
          </div>

          {items.length === 0 ? (
            <p className="rounded-control border border-dashed border-outline-variant p-6 text-center font-body text-body-sm text-graphite">
              Chưa có sản phẩm nào trong phiếu. Chọn SKU ở ô phía trên và bấm <strong>Thêm SKU</strong>.
            </p>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left font-body text-body-sm">
                <thead>
                  <tr className="border-b border-outline-variant/60 text-caption font-semibold uppercase tracking-wider text-graphite">
                    <th className="py-2.5 px-3">SKU</th>
                    <th className="py-2.5 px-3">Tên sản phẩm</th>
                    <th className="py-2.5 px-3 text-right">Tồn hiện tại</th>
                    <th className="py-2.5 px-3 text-right">SL Dự kiến</th>
                    <th className="py-2.5 px-3 text-right">Đơn giá nhập</th>
                    <th className="py-2.5 px-3 text-right">Thao tác</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-surface-container">
                  {items.map((it, idx) => (
                    <tr key={it.sku} className="hover:bg-surface-container-low/50">
                      <td className="py-3 px-3">
                        <code className="font-mono text-caption font-bold text-on-surface">{it.sku}</code>
                      </td>
                      <td className="py-3 px-3">
                        <strong className="block text-on-surface">{it.productName}</strong>
                        {it.variantInfo ? <span className="text-caption text-graphite">{it.variantInfo}</span> : null}
                      </td>
                      <td className="py-3 px-3 text-right font-mono tabular-nums text-graphite">
                        {it.currentOnHand !== undefined ? it.currentOnHand : '—'}
                      </td>
                      <td className="py-3 px-3 text-right font-mono font-bold tabular-nums text-on-surface">
                        {it.expected_quantity}
                      </td>
                      <td className="py-3 px-3 text-right font-mono tabular-nums text-graphite">
                        {it.unit_cost_minor === undefined ? 'Chưa nhập' : `${new Intl.NumberFormat('vi-VN').format(it.unit_cost_minor)} ₫`}
                      </td>
                      <td className="py-3 px-3 text-right">
                        <Button
                          variant="ghost"
                          size="sm"
                          type="button"
                          className="text-error hover:bg-error-container"
                          onClick={() => handleRemoveItem(idx)}
                        >
                          Xóa
                        </Button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>

        <div className="flex flex-wrap items-center justify-end gap-3 pt-2">
          <Button variant="ghost" type="button" onClick={() => navigate(href({ name: 'receipts' }))}>
            Hủy
          </Button>
          <Button type="submit" loading={submitting} disabled={submitting || items.length === 0}>
            Lưu phiếu nháp (DRAFT)
          </Button>
        </div>
      </form>
    </section>
  );
}
