import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { RecommendationDetailPage } from './RecommendationDetailPage';

afterEach(() => cleanup());

describe('RecommendationDetailPage', () => {
  it('discloses score semantics, supplied comparisons and disabled policy actions', async () => {
    render(<RecommendationDetailPage id="40000000-0000-4000-8000-000000000001" mode="default" />);
    await waitFor(() => expect(screen.getByLabelText('Recommendation SHOE-001-BLK-42')).toBeInTheDocument(), { timeout: 3000 });
    expect(screen.getByText('Score không được calibrated', { exact: false })).toBeInTheDocument();
    expect(screen.getByText('ATS fixture: 14 → 11 units', { exact: false })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Apply recommendation' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Dismiss' })).toBeDisabled();
  });

  it('renders an explicit missing recommendation state', async () => {
    render(<RecommendationDetailPage id="missing" mode="default" />);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Không tìm thấy đề xuất' })).toBeInTheDocument());
  });
});
