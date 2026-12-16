import { createRoot } from 'react-dom/client';
import { ListingReviewPanel } from '../../src/features/ai/listing-review/ListingReviewPanel';
import {
  fixturePort,
  fixtureSession,
  fixtureShop,
} from '../../src/features/ai/listing-review/listing-review.test-fixtures';
import { ReviewError } from '../../src/features/ai/listing-review/listing-review.types';
import '../../src/app/styles.css';
import { createListingReviewPort } from '../../src/features/ai/listing-review/listing-review.http';
import { wireShop } from '../../src/features/ai/listing-review/listing-review.wire-fixtures';
import { activateRuntimeAuth } from '../../src/features/auth/auth-runtime';

const port = fixturePort();
const params = new URLSearchParams(location.search);
const wire = createListingReviewPort(async () => [structuredClone(wireShop)]);
if (params.get('transport') === 'wire') activateRuntimeAuth({ bearer: '', csrf: 'fixture-csrf' });
if (params.get('state') === 'error')
  port.groups = async () => {
    throw new ReviewError('failed');
  };
if (params.get('state') === 'loading') port.shops = () => new Promise(() => {});
if (params.get('state') === 'permission') port.shops = async () => [{ ...fixtureShop, canManage: false }];
if (params.get('state') === 'empty')
  port.session = async () => ({
    ...fixtureSession,
    coreEmpty: true,
    catalogEmpty: true,
  });
createRoot(document.getElementById('root')!).render(
  <main className="mx-auto min-w-0 max-w-[1240px] px-4 py-6 sm:px-8">
    <p className="mb-5 text-caption font-semibold text-error">MÔI TRƯỜNG KIỂM THỬ · DỮ LIỆU TỔNG HỢP · KHÔNG GỌI API</p>
    <ListingReviewPanel
      port={params.get('transport') === 'wire' ? wire : params.get('state') === 'unavailable' ? null : port}
    />
  </main>,
);
