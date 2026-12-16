import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { apiFetch } from '../../../api/client';
import { CatalogImagePicker } from './CatalogImagePicker';

vi.mock('../../../api/client', () => ({apiFetch:vi.fn()}));
beforeEach(() => window.history.replaceState(null,'','/products/product?media=1&reviewShop=shop&reviewSession=session&batch=receipt'));
afterEach(() => {
  cleanup();
  window.history.replaceState(null,'','/');
  vi.restoreAllMocks();
  vi.clearAllMocks();
});

it('requests a scoped image on demand and only adds it to the selection after review',async()=>{
  const choose=vi.fn(async()=>{});
  vi.spyOn(URL,'createObjectURL').mockReturnValue('blob:test');
  const revoke=vi.spyOn(URL,'revokeObjectURL').mockImplementation(()=>{});
  vi.mocked(apiFetch).mockResolvedValueOnce(new Response(new Uint8Array([1]),{headers:{'Content-Type':'image/png','X-Image-Count':'1'}}));
  const view=render(<CatalogImagePicker productId="product" disabled={false} choose={choose}/>);
  expect(apiFetch).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText('Xem ảnh từ kênh'));
  await screen.findByRole('img');
  expect(apiFetch).toHaveBeenCalledWith('/api/v1/onboarding/sessions/session/catalog/image?shop_id=shop&product_id=product&preview_id=receipt&index=0',expect.objectContaining({method:'GET'}));
  expect(choose).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText('Chọn ảnh này'));
  expect(choose).toHaveBeenCalledWith([expect.any(File)]);
  view.unmount();
  expect(revoke).toHaveBeenCalledWith('blob:test');
});

it('offers local files after denied access without using an external URL',async()=>{
  const choose=vi.fn();
  vi.mocked(apiFetch).mockResolvedValueOnce(new Response(null,{status:503}));
  render(<CatalogImagePicker productId="product" disabled={false} choose={choose}/>);
  fireEvent.click(screen.getByText('Xem ảnh từ kênh'));
  expect(await screen.findByRole('alert')).toHaveTextContent('thiết bị');
  expect(screen.queryByRole('img')).toBeNull();
  expect(choose).not.toHaveBeenCalled();
});
