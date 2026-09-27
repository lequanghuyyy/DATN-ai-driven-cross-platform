# Week 01 Demo Checklist

- [ ] Backend start thành công
- [ ] Inventory API response thật
- [x] Seller Web load thành công
- [ ] Inventory screen gọi API thật
- [ ] Network tab thấy request React → Go trả response thành công
- [x] Desktop shell
- [x] Mobile browser shell
- [x] React production build
- [x] Capacitor sync
- [ ] Android/iOS native app shell mở được
- [x] Commit hash đã ghi
- [x] Không demo claim chưa triển khai

## Before Recording

1. Start Docker Desktop and confirm `docker compose ps` shows `db`, `migrate`, `api`, and `web` healthy/running.
2. Seed the development database using the repository command.
3. Call `GET /api/v1/inventory/SHOE-001-BLK-42` and save the real status/body.
4. Open `http://localhost:5173/inventory`, submit the same SKU, and capture the browser Network request and rendered response.
5. Keep the current commit hash visible in the demo notes.
6. Do not describe mock Product/Order/Channel/AI screens as runtime features.
