import { ProductThumbnail } from '../../../components/common/ProductThumbnail';
import { Card } from '../../../components/ui/Card';
import { CopyButton } from './CopyButton';
import { formatMinor } from '../../../lib/money';
import type { OrderApiItem } from '../order.api';
import type { components } from '../../../api/generated/openapi';

type POSPaymentDetails = components['schemas']['POSPaymentDetails'];

export interface OrderItemsTableProps {
  items: OrderApiItem[];
  currency: string;
  subtotalFormatted?: string;
  discountFormatted?: string;
  discountMinor?: number;
  totalFormatted: string;
  posPayment?: POSPaymentDetails | null;
}

const posMethodLabels: Record<string, string> = {
  cash: 'Tiền mặt',
  bank_transfer: 'Chuyển khoản',
  cod: 'Thanh toán khi nhận hàng (COD)',
};

export function OrderItemsTable({
  items,
  currency,
  subtotalFormatted,
  discountFormatted,
  discountMinor = 0,
  totalFormatted,
  posPayment,
}: OrderItemsTableProps) {
  return (
    <section aria-labelledby="order-items-heading" className="grid gap-4">
      <div className="flex items-center justify-between">
        <h3 id="order-items-heading" className="font-display text-base font-bold text-on-surface">
          Danh sách sản phẩm ({items.length} dòng hàng)
        </h3>
        <span className="font-body text-body-sm font-semibold text-on-surface">
          Tổng: {totalFormatted}
        </span>
      </div>

      {items.length === 0 ? (
        <Card className="p-6 text-center">
          <p className="font-body text-body-sm text-graphite">Không có thông tin dòng sản phẩm.</p>
        </Card>
      ) : (
        <Card className="overflow-hidden border border-outline-variant/60 p-0 shadow-none">
          {/* Desktop Table (hidden on mobile, visible on md and up) */}
          <div className="hidden overflow-x-auto md:block">
            <table className="w-full text-left font-body text-body-sm">
              <thead className="border-b border-outline-variant/60 bg-surface-container-low text-caption font-semibold uppercase tracking-wider text-graphite">
                <tr>
                  <th scope="col" className="px-4 py-3">Sản phẩm</th>
                  <th scope="col" className="px-4 py-3">SKU</th>
                  <th scope="col" className="px-4 py-3 text-right">Đơn giá</th>
                  <th scope="col" className="px-4 py-3 text-center">Số lượng</th>
                  <th scope="col" className="px-4 py-3 text-right">Thành tiền</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-outline-variant/40">
                {items.map((item, idx) => {
                  const hasAttributes = Boolean(item.color || item.size);
                  const returned = item.returnedQuantity ?? 0;

                  return (
                    <tr key={`${item.sku}-${idx}`} className="hover:bg-surface-container-low/40">
                      {/* Sản phẩm */}
                      <td className="px-4 py-3.5">
                        <div className="flex items-center gap-3">
                          <ProductThumbnail
                            productId={item.productId ?? undefined}
                            mediaId={item.primaryMediaId ?? undefined}
                            className="size-12 shrink-0 rounded-control border border-outline-variant/40"
                          />
                          <div className="min-w-0">
                            <span className="block font-medium text-on-surface">{item.name}</span>
                            {hasAttributes ? (
                              <div className="mt-1 flex flex-wrap items-center gap-1.5">
                                {item.color ? (
                                  <span className="inline-flex items-center rounded bg-surface-container-high px-1.5 py-0.5 text-[11px] font-medium text-graphite">
                                    Màu: {item.color}
                                  </span>
                                ) : null}
                                {item.size ? (
                                  <span className="inline-flex items-center rounded bg-surface-container-high px-1.5 py-0.5 text-[11px] font-medium text-graphite">
                                    Size: {item.size}
                                  </span>
                                ) : null}
                              </div>
                            ) : null}
                          </div>
                        </div>
                      </td>

                      {/* SKU */}
                      <td className="whitespace-nowrap px-4 py-3.5">
                        <div className="inline-flex items-center gap-1.5">
                          <code className="rounded bg-surface-container-low px-1.5 py-0.5 font-mono text-caption font-semibold text-on-surface">
                            {item.sku}
                          </code>
                          <CopyButton text={item.sku} label="Sao chép SKU" />
                        </div>
                      </td>

                      {/* Đơn giá (historical line snapshot) */}
                      <td className="whitespace-nowrap px-4 py-3.5 text-right font-medium text-on-surface">
                        {item.unitPriceFormatted}
                      </td>

                      {/* Số lượng */}
                      <td className="whitespace-nowrap px-4 py-3.5 text-center">
                        <span className="font-semibold text-on-surface">{item.quantity}</span>
                        {returned > 0 ? (
                          <span className="mt-0.5 block text-caption font-medium text-amber-700 dark:text-amber-400">
                            Đã trả: {returned}
                          </span>
                        ) : null}
                      </td>

                      {/* Thành tiền */}
                      <td className="whitespace-nowrap px-4 py-3.5 text-right font-semibold text-on-surface">
                        {item.lineTotalFormatted}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>

          {/* Mobile Card List (visible on mobile, hidden on md and up) */}
          <div className="divide-y divide-outline-variant/40 md:hidden">
            {items.map((item, idx) => {
              const hasAttributes = Boolean(item.color || item.size);
              const returned = item.returnedQuantity ?? 0;

              return (
                <article key={`m-${item.sku}-${idx}`} className="grid gap-3 p-4">
                  <div className="flex items-start gap-3">
                    <ProductThumbnail
                      productId={item.productId ?? undefined}
                      mediaId={item.primaryMediaId ?? undefined}
                      className="size-14 shrink-0 rounded-control border border-outline-variant/40"
                    />
                    <div className="min-w-0 flex-1">
                      <h4 className="font-medium text-on-surface">{item.name}</h4>
                      <div className="mt-1 flex items-center gap-1">
                        <code className="font-mono text-caption text-graphite">{item.sku}</code>
                        <CopyButton text={item.sku} label="Sao chép SKU" />
                      </div>
                      {hasAttributes ? (
                        <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
                          {item.color ? (
                            <span className="inline-flex items-center rounded bg-surface-container-high px-1.5 py-0.5 text-[11px] font-medium text-graphite">
                              Màu: {item.color}
                            </span>
                          ) : null}
                          {item.size ? (
                            <span className="inline-flex items-center rounded bg-surface-container-high px-1.5 py-0.5 text-[11px] font-medium text-graphite">
                              Size: {item.size}
                            </span>
                          ) : null}
                        </div>
                      ) : null}
                    </div>
                  </div>

                  <div className="flex items-center justify-between border-t border-outline-variant/30 pt-2 text-caption">
                    <div className="text-graphite">
                      <span>Đơn giá: {item.unitPriceFormatted}</span>
                      <span className="mx-1.5">·</span>
                      <span>SL: <strong className="text-on-surface">{item.quantity}</strong></span>
                      {returned > 0 ? (
                        <span className="ml-1.5 text-amber-700 dark:text-amber-400">
                          (Đã trả {returned})
                        </span>
                      ) : null}
                    </div>
                    <strong className="font-body text-body-sm font-semibold text-on-surface">
                      {item.lineTotalFormatted}
                    </strong>
                  </div>
                </article>
              );
            })}
          </div>

          {/* Totals & POS payment footer */}
          <footer className="border-t border-outline-variant/60 bg-surface-container-low/40 p-4 sm:p-5">
            <div className="flex flex-col gap-2 sm:ml-auto sm:max-w-xs">
              {subtotalFormatted ? (
                <div className="flex items-center justify-between text-body-sm text-graphite">
                  <span>Tạm tính:</span>
                  <span className="font-medium text-on-surface">{subtotalFormatted}</span>
                </div>
              ) : null}

              {discountMinor > 0 && discountFormatted ? (
                <div className="flex items-center justify-between text-body-sm text-amber-700 dark:text-amber-400">
                  <span>Chiết khấu:</span>
                  <span className="font-medium">-{discountFormatted}</span>
                </div>
              ) : null}

              <div className="flex items-center justify-between border-t border-outline-variant/60 pt-2 font-body text-base font-bold text-on-surface">
                <span>Tổng cộng:</span>
                <span className="text-primary">{totalFormatted}</span>
              </div>

              {/* POS Payment info if available */}
              {posPayment ? (
                <div className="mt-2 rounded-control bg-surface-container-high/60 p-3 text-caption text-graphite">
                  <div className="flex items-center justify-between">
                    <span>Hình thức thanh toán:</span>
                    <strong className="text-on-surface">
                      {posMethodLabels[posPayment.method] ?? posPayment.method}
                    </strong>
                  </div>
                  {posPayment.cash_received_minor != null ? (
                    <div className="mt-1 flex items-center justify-between">
                      <span>Tiền khách đưa:</span>
                      <span className="font-mono text-on-surface">
                        {formatMinor(posPayment.cash_received_minor, currency)}
                      </span>
                    </div>
                  ) : null}
                  {posPayment.change_minor != null ? (
                    <div className="mt-1 flex items-center justify-between">
                      <span>Tiền thối lại:</span>
                      <span className="font-mono text-on-surface">
                        {formatMinor(posPayment.change_minor, currency)}
                      </span>
                    </div>
                  ) : null}
                </div>
              ) : null}
            </div>
          </footer>
        </Card>
      )}
    </section>
  );
}
