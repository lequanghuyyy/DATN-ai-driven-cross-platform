import { useRef, useState } from 'react';
import { createProduct, type CreateProductInput } from '../../../api/products';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { newIdempotencyKey } from '../product.write';

const CODE_PATTERN = /^[A-Z0-9][A-Z0-9._-]*$/;

type FormState = {
  name: string; masterSku: string; category: string; brand: string; description: string;
  sku: string; color: string; size: string; price: string; barcode: string;
};

const emptyForm: FormState = {
  name: '', masterSku: '', category: '', brand: '', description: '', sku: '', color: '', size: '', price: '', barcode: '',
};

function validate(form: FormState): string | null {
  if (!form.name.trim() || form.name.trim().length > 200) return 'Tên sản phẩm là bắt buộc và tối đa 200 ký tự.';
  if (!CODE_PATTERN.test(form.masterSku.trim()) || form.masterSku.trim().length > 64) return 'Master SKU phải gồm A-Z, 0-9, dấu chấm, gạch dưới hoặc gạch ngang; tối đa 64 ký tự.';
  if (!form.category.trim()) return 'Danh mục là bắt buộc.';
  if (!CODE_PATTERN.test(form.sku.trim()) || form.sku.trim().length > 64) return 'Variant SKU không đúng định dạng hoặc dài quá 64 ký tự.';
  if (!CODE_PATTERN.test(form.color.trim()) || form.color.trim().length > 64) return 'Màu là bắt buộc, dùng mã A-Z/0-9 và tối đa 64 ký tự.';
  if (!CODE_PATTERN.test(form.size.trim()) || form.size.trim().length > 32) return 'Kích cỡ là bắt buộc, dùng mã A-Z/0-9 và tối đa 32 ký tự.';
  if (form.price && (!/^\d+$/.test(form.price) || Number(form.price) < 0 || !Number.isSafeInteger(Number(form.price)))) return 'Giá phải là số nguyên không âm.';
  if (form.barcode && !/^\d{8,14}$/.test(form.barcode)) return 'Barcode phải có từ 8 đến 14 chữ số.';
  return null;
}

export function CreateProductPanel({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const [form, setForm] = useState(emptyForm);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const attempt = useRef<{ payload: string; key: string } | null>(null);

  const field = (name: keyof FormState) => ({
    value: form[name],
    onChange: (event: React.ChangeEvent<HTMLInputElement>) => {
      setForm((current) => ({ ...current, [name]: event.target.value }));
      setError(null);
    },
  });

  const submit = async () => {
    const validation = validate(form);
    if (validation) { setError(validation); return; }
    const variant: CreateProductInput['variants'][number] = {
      sku: form.sku.trim(), color: form.color.trim(), size: form.size.trim(),
      ...(form.price ? { price_minor: Number(form.price) } : {}),
      ...(form.barcode ? { barcode: form.barcode } : {}),
    };
    const input: CreateProductInput = {
      name: form.name.trim(), master_sku: form.masterSku.trim(), category: form.category.trim(), currency: 'VND', variants: [variant],
      ...(form.brand.trim() ? { brand: form.brand.trim() } : {}),
      ...(form.description.trim() ? { description: form.description.trim() } : {}),
    };
    const payload = JSON.stringify(input);
    if (!attempt.current || attempt.current.payload !== payload) attempt.current = { payload, key: newIdempotencyKey('product-create') };
    setBusy(true);
    setError(null);
    try {
      await createProduct(input, attempt.current.key);
      attempt.current = null;
      setForm(emptyForm);
      onCreated();
      onClose();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Không tạo được sản phẩm.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <section aria-label="Tạo sản phẩm" className="grid gap-4 rounded-card border border-line bg-white p-5">
      <div className="flex items-start justify-between gap-3"><div><h2 className="font-display text-lg font-bold">Thêm sản phẩm</h2><p className="font-body text-caption text-graphite">Sản phẩm mới được tạo ở trạng thái draft với tồn kho bằng 0.</p></div><Button variant="ghost" size="sm" onClick={onClose}>Đóng</Button></div>
      <div className="grid gap-3 sm:grid-cols-2">
        <Input label="Tên sản phẩm" maxLength={200} {...field('name')} />
        <Input label="Master SKU" maxLength={64} {...field('masterSku')} />
        <Input label="Danh mục" {...field('category')} />
        <Input label="Thương hiệu (không bắt buộc)" {...field('brand')} />
        <Input label="Mô tả (không bắt buộc)" className="sm:col-span-2" {...field('description')} />
        <Input label="Variant SKU" maxLength={64} {...field('sku')} />
        <Input label="Màu" maxLength={64} {...field('color')} />
        <Input label="Kích cỡ" maxLength={32} {...field('size')} />
        <Input label="Giá VND (không bắt buộc)" inputMode="numeric" {...field('price')} />
        <Input label="Barcode (không bắt buộc)" inputMode="numeric" maxLength={14} {...field('barcode')} />
      </div>
      {error ? <p role="alert" className="font-body text-body-sm text-error">{error}</p> : null}
      <Button onClick={() => void submit()} loading={busy} loadingLabel="Đang tạo…" className="justify-self-start">Tạo sản phẩm</Button>
    </section>
  );
}
