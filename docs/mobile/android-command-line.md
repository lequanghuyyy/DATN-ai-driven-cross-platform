# Build và chạy Android thật chỉ bằng SDK Command-line Tools (không cần Android Studio)

Dự án đã có Android native project, Gradle Wrapper 8.14.3, AGP 8.13.0 và compileSdk 36. Có thể build debug APK trên Windows/Linux/macOS mà không cần chạy IDE Android Studio. Không cần cài Gradle toàn cục. Các lệnh bên dưới **build trên máy tính và cài APK lên điện thoại Android qua USB**; chúng không biên dịch trên chính điện thoại.

## 1. Cần cài trên máy tính

- Node.js 24 (theo .nvmrc) và npm; chạy npm ci ở apps/seller.
- JDK 21 (cấu hình JAVA_HOME, java -version).
- Gói Android SDK **Command-line Tools** giải nén đúng cấu trúc ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager.bat trên Windows.
- SDK Platform android-36, Build Tools 36.0.0 và Platform Tools (ADB).
- Một điện thoại Android API >= 24, cáp USB truyền dữ liệu, bật Developer options > USB debugging, chấp nhận hộp thoại RSA của máy tính. Windows có thể cần USB driver của hãng.
- Kết nối internet lần build đầu để Gradle Wrapper tải Gradle và các dependencies.

Không chạy npx cap add android: dự án apps/seller/android đã tồn tại trong Git.

### Ví dụ PowerShell trên Windows

Sau khi tải Android SDK Command-line Tools từ trang Android Developers, giả sử bạn đặt SDK ở C:\Android\Sdk và giải nén nội dung package vào C:\Android\Sdk\cmdline-tools\latest\ (phải có latest\bin\sdkmanager.bat):

~~~powershell
$env:ANDROID_HOME = "C:\Android\Sdk"
$env:ANDROID_SDK_ROOT = $env:ANDROID_HOME
$env:JAVA_HOME = "C:\Program Files\Eclipse Adoptium\jdk-21" # Đổi sang thư mục JDK 21 thực tế
$env:Path = "$env:JAVA_HOME\bin;$env:ANDROID_HOME\cmdline-tools\latest\bin;$env:ANDROID_HOME\platform-tools;$env:Path"

& "$env:ANDROID_HOME\cmdline-tools\latest\bin\sdkmanager.bat" --sdk_root="$env:ANDROID_HOME" "platform-tools" "platforms;android-36" "build-tools;36.0.0"
& "$env:ANDROID_HOME\cmdline-tools\latest\bin\sdkmanager.bat" --sdk_root="$env:ANDROID_HOME" --licenses

java -version
& "$env:ANDROID_HOME\platform-tools\adb.exe" devices -l
~~~

Nếu PATH hoặc ANDROID_HOME/JAVA_HOME chỉ đặt trong cửa sổ PowerShell hiện tại, phải thiết lập lại ở cửa sổ mới hoặc lưu thành environment variables người dùng.

## 2. Bắt buộc cấu hình API HTTPS thực sự truy cập được từ điện thoại

Ứng dụng Android đóng gói giao diện React vào APK, không chạy Vite dev server.

**VITE_API_URL phải là HTTPS origin của Go API**, ví dụ một tên miền HTTPS đã cấu hình reverse proxy hoặc HTTPS tunnel. Đây là public URL, không phải secret. Chỉ dùng giá trị bạn đã kiểm soát và tin cậy.

~~~powershell
$env:VITE_API_URL = "https://api.example.com" # THAY BẰNG backend HTTPS CỦA BẠN
~~~

Backend Go trong docker-compose.yaml mặc định bind API vào **127.0.0.1** trên máy tính, nên **không thể trực tiếp truy cập từ điện thoại**. Cần cung cấp reverse proxy / HTTPS tunnel với chứng chỉ TLS tin cậy và URL truy cập được từ điện thoại, hoặc triển khai backend tại HTTPS host riêng.

Yêu cầu backend:

- WEBVIEW_ORIGINS chứa chính xác https://localhost (Android Capacitor).
- Nếu test cả iOS, chứa thêm capacitor://localhost.
- HTTPS API nhận request từ WebView; không dùng CORS wildcard hoặc bỏ RBAC/CSRF.
- Mobile dùng opaque bearer lưu trong Android secure storage. Không đưa khóa sàn, AI model API key, DB secret vào VITE_*.
- Test kết nối từ điện thoại bằng Chrome mở health endpoint HTTPS của Go API. Sau đó mới test API qua app.

Không thay VITE_API_URL bằng http://192.168.x.x, http://localhost, https://localhost hay 10.0.2.2; chúng không đáp ứng chính sách HTTPS non-loopback của app. Đổi URL phải rebuild và sync lại.

## 3. Build APK và cài trực tiếp lên điện thoại

Tại thư mục gốc repository:

~~~powershell
cd apps/seller
npm ci
npm run android:device:doctor
npm run android:device:build
npm run android:device:install
~~~

Hoặc một lệnh build + cài + mở:

~~~powershell
npm run android:device:test
~~~

Nếu kết nối nhiều điện thoại:

~~~powershell
& "$env:ANDROID_HOME\platform-tools\adb.exe" devices -l
npm run android:device:test -- --serial R58M12345
~~~

Thay R58M12345 bằng serial thật. Script từ chối cài nhầm lên máy khác hoặc máy chưa cấp quyền.

Các chế độ:

| Lệnh npm | Chức năng |
| --- | --- |
| android:device:doctor | Kiểm tra Node/JDK/SDK/Gradle wrapper, API URL và liệt kê ADB devices; chưa cần cắm điện thoại để chỉ build APK |
| android:device:build | Build React production -> Capacitor sync Android -> Gradle Wrapper assembleDebug |
| android:device:install | Cài APK đã build bằng adb install -r và mở com.datt.seller/.MainActivity |
| android:device:test | Build + install + launch trên điện thoại đã cấp quyền |
| android:device:restart | Force-stop và khởi chạy app để kiểm chứng restore session (không xóa data) |

Debug APK nằm ở:

~~~text
apps/seller/android/app/build/outputs/apk/debug/app-debug.apk
~~~

Script in SHA-256 của APK để xác định bản build. Đây là **debug APK**, không phải production-signed release APK. adb install -r mặc định giữ lại dữ liệu app nên phù hợp kiểm tra secure session qua lần cập nhật. Không dùng adb uninstall trong bài test restore session: uninstall xóa application data.

Nếu chỉ muốn chạy Gradle bằng tay (Windows):

~~~powershell
cd apps/seller
npm run build
npx cap sync android
cd android
.\gradlew.bat assembleDebug
~~~

Để kiểm tra thông báo crash Android không cần Android Studio:

~~~powershell
& "$env:ANDROID_HOME\platform-tools\adb.exe" logcat -d -s AndroidRuntime:E Capacitor:V
~~~

Không gửi log chứa credentials/tokens cho người khác. Nếu app hiện màn hình lỗi backend, kiểm tra VITE_API_URL, HTTPS certificate, WEBVIEW_ORIGINS và kết nối mạng của điện thoại.

## 4. Checklist test trên điện thoại

1. Cắm USB, adb devices -l phải là trạng thái device (không unauthorized/offline).
2. Chạy android:device:test, xác nhận APK cài và ứng dụng mở.
3. Login bằng tài khoản test từ Go API, kiểm tra role ADMIN/STAFF.
4. Force-stop bằng android:device:restart hoặc đóng hẳn app; mở lại, phiên còn hạn phải khôi phục.
5. Logout rồi mở lại app, phải yêu cầu login.
6. Test session revoked/expired theo backend fixture hoặc thời hạn test; gọi lại API phải nhận 401.
7. Tắt mạng điện thoại rồi mở lại; không được xóa session còn hiệu lực. Bật mạng lại và Retry.
8. Kiểm tra STAFF không gọi được ADMIN-only API dù sửa UI.

**Giới hạn kiểm chứng:** Script chỉ chứng minh toolchain, build, cài và mở Activity nếu các lệnh thành công. Nó không thể tự khẳng định đăng nhập/secure storage/CSRF thực sự PASS chỉ qua adb am start. Ghi commit SHA, APK checksum, tên máy, phiên bản Android, API origin (không chứa secret), kết quả test thủ công và screenshot (che dữ liệu nhạy cảm).

## 5. Xử lý sự cố

- ANDROID_HOME/SDK không hợp lệ: kiểm tra đường dẫn ANDROID_HOME/platforms/android-36 và build-tools/36.0.0.
- Java không đủ 21: trỏ JAVA_HOME đến JDK 21, mở terminal mới.
- Device unauthorized: chấp nhận USB debugging RSA trên điện thoại, thử cáp/driver khác.
- INSTALL_FAILED_UPDATE_INCOMPATIBLE: APK cũ có chữ ký khác. Sao lưu dữ liệu test trước khi tự quyết định gỡ app; gỡ sẽ xóa session/data.
- App mở nhưng không đăng nhập: không phải lỗi Gradle; kiểm tra public HTTPS Go API, DNS/TLS, exact WebView Origin.
- Không được đổi sang HTTP hoặc tắt certificate validation để qua test.

## 6. Tài liệu gốc

- Android SDK Command-line Tools/sdmanager: https://developer.android.com/tools/sdkmanager
- Android SDK packages: https://developer.android.com/tools
- Android Platform Tools/ADB: https://developer.android.com/tools/releases/platform-tools
- Capacitor Android environment setup: https://capacitorjs.com/docs/getting-started/environment-setup

Android Studio vẫn là đường IDE được Capacitor giới thiệu, nhưng workflow Gradle + SDK command-line đủ để build/debug APK của dự án này khi cài đúng toolchain.