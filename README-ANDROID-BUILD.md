# 🚀 Hướng dẫn Build Android APK không cần Android Studio

Dự án DATT Seller đã được cấu hình để build APK trực tiếp bằng Android SDK Command-line Tools.

## ✅ Checklist yêu cầu

- [x] Java JDK đã cài (version 21 ✓)
- [ ] Android SDK Command-line Tools (cần cài đặt)
- [x] Node.js >= 24 (đã cài)
- [ ] Điện thoại Android với USB Debugging enabled

## 🎯 Setup nhanh (3 bước)

### Bước 1: Cài đặt Android SDK Command-line Tools

```powershell
# Chạy script setup tự động
.\scripts\setup-android-sdk.ps1
```

Script sẽ hướng dẫn bạn:
1. Tải Android Command-line Tools
2. **Giải nén và sắp xếp thư mục đúng cấu trúc**
3. Thiết lập biến môi trường
4. Cài đặt các components cần thiết

**⚠️ LƯU Ý QUAN TRỌNG về cấu trúc thư mục:**

Sau khi giải nén, bạn cần sắp xếp thành cấu trúc:
```
C:\Android\cmdline-tools\latest\bin\sdkmanager.bat
```

**KHÔNG PHẢI:**
```
C:\Android\cmdline-tools\bin\sdkmanager.bat  ← SAI
C:\Android\latest\bin\sdkmanager.bat         ← SAI
```

👉 **Xem hướng dẫn chi tiết có hình ảnh:** [docs/ANDROID_SDK_SETUP_VISUAL.md](docs/ANDROID_SDK_SETUP_VISUAL.md)

**Hoặc thực hiện thủ công:**

1. **Download**: https://developer.android.com/studio#command-tools
2. **Giải nén** file `commandlinetools-win-*.zip`
3. **Sắp xếp thư mục**:
   ```powershell
   # Tạo cấu trúc
   mkdir C:\Android\cmdline-tools\latest
   
   # Di chuyển nội dung giải nén vào
   Move-Item Downloads\cmdline-tools\* C:\Android\cmdline-tools\latest\
   ```
4. **Thiết lập biến môi trường**:
   ```powershell
   $env:ANDROID_HOME = "C:\Android"
   $env:ANDROID_SDK_ROOT = "C:\Android"
   $env:PATH += ";$env:ANDROID_HOME\cmdline-tools\latest\bin;$env:ANDROID_HOME\platform-tools"
   ```
5. **Cài components**:
   ```powershell
   sdkmanager --licenses
   sdkmanager "platform-tools" "platforms;android-36" "build-tools;36.0.1"
   ```

### Bước 2: Build APK

```powershell
# Build Debug APK (test)
.\scripts\build-android.ps1

# Build và cài luôn lên điện thoại
.\scripts\build-android.ps1 -Install

# Build Release APK (production)
.\scripts\build-android.ps1 -Release
```

### Bước 3: Test trên điện thoại

```powershell
# Kiểm tra thiết bị đã kết nối
adb devices

# Cài APK
adb install -r apps\seller\android\app\build\outputs\apk\debug\app-debug.apk

# Xem logs
adb logcat | Select-String "DATT"
```

## 📱 Cách bật USB Debugging trên điện thoại

1. Mở **Settings** → **About phone**
2. Tap vào **"Build number"** 7 lần
3. Quay lại **Settings** → **Developer options**
4. Bật **"USB debugging"**
5. Kết nối USB và chấp nhận prompt trên điện thoại

## 📦 Output files

Sau khi build, APK sẽ có tại:

- **Debug APK**: `apps\seller\android\app\build\outputs\apk\debug\app-debug.apk`
- **Release APK**: `apps\seller\android\app\build\outputs\apk\release\app-release.apk`

## 🛠️ Build thủ công (không dùng script)

```powershell
# 1. Build web app
cd apps\seller
npm run build

# 2. Sync Capacitor
npx cap sync android

# 3. Build APK
cd android
.\gradlew assembleDebug

# 4. Cài lên điện thoại
cd ..\..\..\
adb install -r apps\seller\android\app\build\outputs\apk\debug\app-debug.apk
```

## 🎓 Hướng dẫn chi tiết

- **Android Build Guide**: [apps/seller/android/BUILD_GUIDE.md](apps/seller/android/BUILD_GUIDE.md)
- **Quick Start**: [apps/seller/android/README.md](apps/seller/android/README.md)

## 📋 Thông tin dự án

- **Package**: `com.datt.seller`
- **App Name**: DATT Seller
- **Min SDK**: Android 7.0 (API 24)
- **Target SDK**: Android 15 (API 36)
- **Framework**: Capacitor 8.0

## 🐛 Troubleshooting

| Lỗi | Giải pháp |
|-----|-----------|
| `ANDROID_HOME not set` | Thiết lập biến môi trường (xem Bước 1) |
| `sdkmanager not found` | Thêm vào PATH và restart terminal |
| `device unauthorized` | Chấp nhận USB debugging trên điện thoại |
| `Build failed` | Chạy `.\scripts\build-android.ps1 -Clean` |
| `adb not found` | Cài platform-tools: `sdkmanager "platform-tools"` |

## 🔧 Scripts có sẵn

| Script | Mô tả |
|--------|-------|
| `.\scripts\setup-android-sdk.ps1` | Hướng dẫn setup Android SDK |
| `.\scripts\build-android.ps1` | Build APK tự động |
| `.\scripts\build-android.ps1 -Install` | Build và cài lên điện thoại |
| `.\scripts\build-android.ps1 -Release` | Build release APK |
| `.\scripts\build-android.ps1 -Clean` | Clean build |

## 💡 Tips

- **Build lần đầu** sẽ tải Gradle dependencies (có thể mất vài phút)
- **Debug APK** (~10-20MB) dùng để test, không cần keystore
- **Release APK** cần keystore để sign (xem BUILD_GUIDE.md)
- Dùng **-Install** để tự động cài sau khi build thành công
- **adb logcat** để xem logs realtime từ app

## 🌟 Tính năng

✅ Build APK không cần Android Studio  
✅ Scripts tự động hóa hoàn toàn  
✅ Support cả Debug và Release builds  
✅ Tự động sync Capacitor  
✅ Cài đặt trực tiếp lên điện thoại  
✅ Hướng dẫn chi tiết từng bước  

---

Có vấn đề? Xem [BUILD_GUIDE.md](apps/seller/android/BUILD_GUIDE.md) hoặc tạo issue.
