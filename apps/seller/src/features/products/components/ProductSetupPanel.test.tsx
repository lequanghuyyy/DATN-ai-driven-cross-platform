import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { ProductSetupPanel, quantity } from "./ProductSetupPanel";
import type { ProductApiDetail } from "../product.detail.api";
import { getProductSetup } from "../../../api/onboarding";
import { wizardApi } from "../../../api/onboarding-wizard";
vi.mock("../../../api/onboarding", () => ({ getProductSetup: vi.fn() }));
vi.mock("../../../api/onboarding-wizard", () => ({
  wizardApi: { preview: vi.fn(), confirm: vi.fn() },
}));
afterEach(cleanup);
it("distinguishes an uncounted variant from zero", () => {
  expect(quantity("")).toBeNull();
  expect(quantity("0")).toBe(0);
  for (const input of ["1.5", "-1", "2e3", "2000000001"])
    expect(quantity(input)).toBeNull();
});
it("keeps both shoe sizes isolated and cannot activate an unverified catalog", async () => {
  const product = {
    id: "shoe",
    status: "draft",
    variants: ["42", "43"].map((size) => ({
      id: size,
      size,
      sku: "SH-" + size,
      color: "BLACK",
    })),
  } as ProductApiDetail;
  const links = [
    ["42", "Shopify", "SH-42"],
    ["42", "WooCommerce", "WC-GTT-1"],
    ["43", "Shopify", "SH-43"],
    ["43", "Lazada", "GK1"],
  ].map(([size, channel, sku]) => ({
    variant_id: size!,
    listing_id: sku!,
    channel: channel!,
    channel_id: channel!,
    external_sku: sku!,
    platform: channel!,
    current: true,
    listed: false,
    session_id: "catalog",
    scan_mode: "CATALOG_ONLY",
    revision: "1",
    status: "REVIEW_READY",
    issues: ["CONTROL_DISABLED"],
  }));
  vi.mocked(getProductSetup).mockResolvedValue({
    product_id: "shoe",
    shop_id: "shop",
    media_preview: "batch",
    media_session: "catalog",
    has_image: true,
    links,
  });
  render(<ProductSetupPanel product={product} lifecycle={vi.fn()} />);
  const input = await screen.findByLabelText("Thực đếm · 42");
  expect(input).toHaveValue("");
  fireEvent.change(input, { target: { value: "4" } });
  fireEvent.change(screen.getByLabelText("WooCommerce · WC-GTT-1"), {
    target: { value: "5" },
  });
  expect(screen.getByText(/Vượt số đếm/)).toBeInTheDocument();
  fireEvent.change(screen.getByLabelText("WooCommerce · WC-GTT-1"), {
    target: { value: "2" },
  });
  fireEvent.change(screen.getByLabelText("Shopify · SH-42"), {
    target: { value: "1" },
  });
  expect(screen.getByText(/Còn 1 chưa phân bổ/)).toBeInTheDocument();
  expect(screen.getByLabelText("Thực đếm · 43")).toHaveValue("");
  expect(
    screen.getByText("Kích hoạt đồng bộ").closest("button"),
  ).toBeDisabled();
  expect(wizardApi.confirm).not.toHaveBeenCalled();
  expect(wizardApi.preview).not.toHaveBeenCalled();
});
