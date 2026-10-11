# 📱 Hướng dẫn cài đặt Android SDK Command-line Tools (Chi tiết có hình ảnh)

## 📥 Bước 1: Tải file

1. Truy cập: https://developer.android.com/studio#command-tools
2. Cuộn xuống phần **"Command line tools only"**
3. Click vào **Windows** để tải file ZIP (khoảng 150MB)
4. File tải về: `commandlinetools-win-XXXXXXXX_latest.zip`

## 📂 Bước 2: Giải nén và sắp xếp thư mục

### ⚠️ QUAN TRỌNG: Cấu trúc thư mục

Android SDK **BẮT BUỘC** cấu trúc thư mục chính xác sau:
```
C:\Android\cmdline-tools\latest\bin\sdkmanager.bat
```

### 🔧 Các bước thực hiện

#### A. Tạo thư mục gốc

```powershell
# Mở PowerShell và chạy:
mkdir C:\Android
```

#### B. Giải nén file

Sau khi tải về `commandlinetools-win-*.zip`, giải nén file.

**Cấu trúc NGAY SAU KHI giải nén:**
```
Downloads\
  └── cmdline-tools\          ← Thư mục từ file ZIP
      ├── bin\
      │   ├── sdkmanager.bat
      │   ├── avdmanager.bat
      │   └── ...
      ├── lib\
      │   └── *.jar
      ├── source.properties
      └── NOTICE.txt
```

#### C. Di chuyển vào vị trí đúng

Bạn cần tạo thêm thư mục `latest` và di chuyển nội dung vào.

**Cách 1: Thủ công bằng File Explorer**

1. Mở `C:\` và tạo thư mục `Android`
2. Trong `C:\Android\`, tạo thư mục `cmdline-tools`
3. Trong `C:\Android\cmdline-tools\`, tạo thư mục `latest`
4. Copy/di chuyển TẤT CẢ nội dung từ thư mục giải nén vào `C:\Android\cmdline-tools\latest\`

```
Từ:  Downloads\cmdline-tools\bin\
      Downloads\cmdline-tools\lib\
      Downloads\cmdline-tools\*.properties

Đến:  C:\Android\cmdline-tools\latest\bin\
      C:\Android\cmdline-tools\latest\lib\
      C:\Android\cmdline-tools\latest\*.properties
```

**Cách 2: Dùng PowerShell**

```powershell
# Tạo cấu trúc thư mục
mkdir C:\Android\cmdline-tools\latest

# Di chuyển nội dung (thay đổi đường dẫn Downloads nếu khác)
$source = "$env:USERPROFILE\Downloads\cmdline-tools"
$dest = "C:\Android\cmdline-tools\latest"

# Di chuyển tất cả file và thư mục
Move-Item "$source\*" $dest -Force

# Xóa thư mục rỗng
Remove-Item $source
```

#### D. Kiểm tra cấu trúc cuối cùng

**Cấu trúc ĐÚNG sau khi sắp xếp:**
```
C:\Android\
  └── cmdline-tools\
      └── latest\                     ← BẮT BUỘC phải là "latest"
          ├── bin\
          │   ├── sdkmanager.bat     ← File này phải tồn tại
          │   ├── avdmanager.bat
          │   ├── apkanalyzer.bat
          │   ├── lint.bat
          │   └── ...
          ├── lib\
          │   ├── sdkmanager-classpath.jar
          │   ├── common.jar
          │   └── ...
          ├── source.properties
          ├── NOTICE.txt
          └── package.xml
```

**Kiểm tra bằng PowerShell:**
```powershell
# Nên trả về True
Test-Path C:\Android\cmdline-tools\latest\bin\sdkmanager.bat

# Xem nội dung thư mục
dir C:\Android\cmdline-tools\latest
```

### ❌ SAI - Cấu trúc không đúng

```
C:\Android\
  └── cmdline-tools\          ← SAI: Thiếu thư mục "latest"
      ├── bin\
      └── lib\
```

```
C:\Android\
  └── latest\                 ← SAI: Thiếu thư mục "cmdline-tools"
      ├── bin\
      └── lib\
```

```
C:\Android\
  └── cmdline-tools\
      └── cmdline-tools\      ← SAI: Lồng nhau
          ├── bin\
          └── lib\
```

## 🌍 Bước 3: Thiết lập biến môi trường

### Option A: Vĩnh viễn (Khuyến nghị)

#### 1. Mở System Environment Variables

**Cách 1: Qua Control Panel**
- Start Menu → gõ "environment"
- Click "Edit the system environment variables"
- Click nút "Environment Variables..."

**Cách 2: Qua Run**
- Nhấn `Win + R`
- Gõ: `sysdm.cpl`
- Tab "Advanced" → "Environment Variables..."

#### 2. Thêm biến mới

Trong phần **"User variables"** hoặc **"System variables"**:

**Thêm ANDROID_HOME:**
- Click "New..."
- Variable name: `ANDROID_HOME`
- Variable value: `C:\Android`
- Click OK

**Thêm ANDROID_SDK_ROOT:**
- Click "New..."
- Variable name: `ANDROID_SDK_ROOT`
- Variable value: `C:\Android`
- Click OK

#### 3. Chỉnh sửa PATH

**Tìm biến PATH:**
- Chọn biến `Path` trong danh sách
- Click "Edit..."

**Thêm 2 đường dẫn mới:**
- Click "New" và thêm: `%ANDROID_HOME%\cmdline-tools\latest\bin`
- Click "New" và thêm: `%ANDROID_HOME%\platform-tools`

```
Danh sách PATH sẽ có thêm:
...
%ANDROID_HOME%\cmdline-tools\latest\bin
%ANDROID_HOME%\platform-tools
...
```

#### 4. Áp dụng và kiểm tra

- Click OK để đóng tất cả hộp thoại
- **RESTART PowerShell/Terminal**
- Kiểm tra:

```powershell
# Kiểm tra biến môi trường
echo $env:ANDROID_HOME
# Output: C:\Android

# Kiểm tra sdkmanager
sdkmanager --version
# Output: (version number)
```

### Option B: Tạm thời (Chỉ cho session hiện tại)

```powershell
$env:ANDROID_HOME = "C:\Android"
$env:ANDROID_SDK_ROOT = "C:\Android"
$env:PATH += ";C:\Android\cmdline-tools\latest\bin;C:\Android\platform-tools"
```

⚠️ **Lưu ý**: Biến này sẽ mất khi đóng PowerShell!

## 📦 Bước 4: Cài đặt Android SDK Components

Sau khi thiết lập biến môi trường và restart terminal:

```powershell
# Kiểm tra sdkmanager hoạt động
sdkmanager --version

# Chấp nhận licenses
sdkmanager --licenses
# → Nhập 'y' cho tất cả prompts

# Cài đặt components cần thiết
sdkmanager "platform-tools"
sdkmanager "platforms;android-36"
sdkmanager "build-tools;36.0.1"

# (Tùy chọn) Cài emulator nếu cần
sdkmanager "emulator"
sdkmanager "system-images;android-36;google_apis;x86_64"
```

### Cấu trúc thư mục sau khi cài đặt

```
C:\Android\
  ├── cmdline-tools\
  │   └── latest\
  │       └── bin\
  ├── platform-tools\        ← Mới: chứa adb.exe, fastboot.exe
  │   ├── adb.exe
  │   └── fastboot.exe
  ├── platforms\             ← Mới: Android platforms
  │   └── android-36\
  ├── build-tools\           ← Mới: Build tools
  │   └── 36.0.1\
  ├── emulator\              ← Nếu cài emulator
  └── system-images\         ← Nếu cài emulator
```

## ✅ Bước 5: Kiểm tra cài đặt

```powershell
# Chạy script kiểm tra
cd d:\DATNCNTT\DATT-ai-driven-cross-platform
.\scripts\check-android-env.ps1
```

Kết quả mong đợi:
```
[1/5] Checking Java...
  OK: java version "21.0.1"
[2/5] Checking Node.js...
  OK: Node v24.9.0
[3/5] Checking Android SDK...
  OK: ANDROID_HOME = C:\Android
[4/5] Checking ADB...
  OK: Android Debug Bridge version 1.0.41
[5/5] Checking Gradle...
  OK: Gradle wrapper found

Ready to build APK!
```

## 🚀 Bước 6: Build APK

```powershell
# Build debug APK
.\scripts\build-android.ps1

# Build và cài lên điện thoại
.\scripts\build-android.ps1 -Install
```

## 🐛 Troubleshooting

### Lỗi: "sdkmanager is not recognized"

**Nguyên nhân:** PATH chưa được thiết lập đúng hoặc terminal chưa restart

**Giải pháp:**
1. Kiểm tra PATH có đường dẫn: `C:\Android\cmdline-tools\latest\bin`
2. **Restart PowerShell/Terminal**
3. Chạy lại: `sdkmanager --version`

### Lỗi: "Could not determine SDK root"

**Nguyên nhân:** Cấu trúc thư mục sai, thiếu thư mục "latest"

**Giải pháp:**
1. Kiểm tra cấu trúc: `C:\Android\cmdline-tools\latest\bin\sdkmanager.bat`
2. Nếu sai, di chuyển lại theo hướng dẫn Bước 2

### Lỗi: "Failed to find target with hash string 'android-36'"

**Nguyên nhân:** Chưa cài platform Android 15 (API 36)

**Giải pháp:**
```powershell
sdkmanager "platforms;android-36"
```

### Lỗi: "No toolchains found"

**Nguyên nhân:** Chưa cài build-tools

**Giải pháp:**
```powershell
sdkmanager "build-tools;36.0.1"
```

## 📚 Tài liệu tham khảo

- **Official Android SDK Command-line Tools**: https://developer.android.com/studio/command-line
- **sdkmanager reference**: https://developer.android.com/studio/command-line/sdkmanager
- **Environment variables in Windows**: https://docs.microsoft.com/en-us/windows/win32/procthread/environment-variables

---

✅ **Hoàn tất!** Bây giờ bạn có thể build APK mà không cần Android Studio.
