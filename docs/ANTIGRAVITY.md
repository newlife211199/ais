# Antigravity: kết quả kiểm chứng cách ly — 2026-12-09

**Chưa thể bật chuyển nhiều tài khoản an toàn cho lệnh `agy` nguyên bản.**
Đã kiểm tra trực tiếp `agy 1.5.27` trên macOS ARM64. CLI tương tác nhận tài khoản
mặc định dù được truyền thư mục riêng rỗng. Đây là lỗi của giả thuyết cách ly đang
thử, không phải bằng chứng rằng mọi phiên bản Antigravity đều không thể cách ly.

## Các phép thử thực tế

Giữ nguyên HOME, cwd và executable chính thức. Không dùng API key, không gửi prompt,
không gọi quota API, không đọc/xuất Keychain secret, không logout hoặc đăng nhập tài
khoản thứ hai. Lệnh metadata `agy models` có thể liên hệ Google và để native refresh
credential hiện có; không coi đây là thao tác chắc chắn không ghi dữ liệu.

| Thử nghiệm trên thư mục rỗng | Kết quả |
|---|---|
| `ANTIGRAVITY_GEMINI_DIR` + `ANTIGRAVITY_APP_DATA_DIR=antigravity-cli` + `AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1` | `models` exit 0; thư mục riêng không có file |
| Thêm `ANTIGRAVITY_CREDENTIAL_SCOPE` riêng | Cùng kết quả; không xác nhận cách ly |
| `GEMINI_HOME` + force-file | Cùng kết quả |
| Force-file với giá trị `true` | Cùng kết quả |
| `ANTIGRAVITY_CONFIG_REL_DIR` riêng + force-file | Cùng kết quả |
| `agy --gemini-dir <root> --app-data-dir antigravity-cli models` | Exit 2, từ chối cờ ngoài ACP |
| CLI tương tác với biến native-dir và force-file | Tự nhận tài khoản Google AI Pro mặc định |
| CLI tương tác với GEMINI_HOME, credential scope và force-file | Tự nhận cùng tài khoản mặc định |

Exit 0 của `models` đơn lẻ **không chứng minh identity**, vì có thể liên quan cache.
Hai kiểm tra tương tác mới trực tiếp cho thấy tài khoản mặc định được nhận lại.
Log native chỉ được kiểm tra những dòng liên quan lựa chọn backend/path: app data
vẫn là `~/.gemini/antigravity-cli`. Log nhận diện force-file, nhưng điều đó không
đồng nghĩa thư mục token đã riêng. Tên backend `keyring` trong log cũng không đủ
để kết luận chính xác token được đọc từ Keychain hay file qua lớp trừu tượng đó.
Không lưu email, token, authorization code hay toàn bộ log native vào repository.

**Lưu ý phép thử:** `--help` có thể trả về 0 trước khi xác thực cờ. Phải thử cờ bằng
lệnh thật; không dùng help-success làm bằng chứng hỗ trợ profile.

## Tài liệu và dự án đối chiếu

- [Google: authentication](https://antigravity.google/docs/install/?tab=cli)
  mô tả xác thực native và credential dùng chung giữa các sản phẩm.
- [Google: ACP](https://antigravity.google/docs/cli/acp/) và help của binary có
  `agy acp --login`, `--gemini-dir`, `--app-data-dir`. Đây là đường đăng nhập chính
  thức cho client ACP. ACP dùng JSON-RPC, không cung cấp giao diện tương tác native
  thay thế được `agy` theo yêu cầu AIS.
- [T3 Code #41973](https://github.com/pingdotgg/t3code/issues/41973) và
  [PR #49713](https://github.com/pingdotgg/t3code/pull/49713) ghi nhận biến force-file
  đã thay đổi và nguy cơ nhiều ACP profile dùng chung Keychain. Đây là căn cứ thử
  nghiệm, không phải chứng nhận cho lệnh interactive của AIS.
- [Google #2030](https://github.com/google-antigravity/antigravity-cli/issues/2030)
  ghi nhận xung đột refresh giữa file và Keychain trên các bản cũ, được gắn nhãn
  sửa trong 1.5.25. Không suy diễn lỗi đó vẫn tồn tại trên 1.5.27; vẫn cần kiểm chứng
  vòng đời refresh của phương án mới.

Đã đối chiếu T3 Code tại commit `7df072d2051df941090832f11ecdabb694903e95`, các
file `antigravityAuthSupport.ts`, `acp/AntigravityProfilePaths.ts` và
`Drivers/AntigravityUsage.ts` dưới `apps/server/src/provider`. Phương án ACP/file
hoặc thay HOME của client đó không chứng minh cách ly cho CLI nguyên bản AIS.
`AGY_ACCOUNT` có thông báo binary liên quan Plugins Manager; chưa có bằng chứng
biến đó chọn tài khoản Google dùng cho model.

## Quyết định triển khai

- Giữ native `agy` passthrough, bảo toàn argv, stdin, HOME và giao diện.
- Chặn add/login/select managed Antigravity trước khi gọi native authentication.
  Adapter không được lấy status chung rồi báo thành công cho profile mới.
- `doctor` trả lỗi nếu registry có profile không được hỗ trợ. Có thể dùng
  `ais rm agy <name>` để gỡ đăng ký; dữ liệu còn lại được giữ cho phiên đang chạy.
  `ais agy default` chỉ bỏ lựa chọn, không xóa profile khỏi registry.
- Không dùng ACP làm giao diện thay thế, đổi HOME, thay token toàn cục hoặc bật
  vòng xoay tài khoản. Không cần người dùng OAuth lần hai khi chưa chứng minh được
  nơi lưu credential độc lập.

Đây là chặn do kiểm thử thất bại, không phải adapter nhiều tài khoản đã hoàn thành.

## Tái lập và các cổng còn thiếu

```sh
# Thủ công, ngoài make test; dùng đúng executable chính thức, không trỏ AIS shim.
python3 tests/native_agy_probe.py --native /absolute/path/to/agy
```

Script chạy `--version` và sáu negative control bằng `models`; xuất JSON chỉ gồm
version, mã thoát, phân loại và số file trong root tạm. Không xuất raw stdout/stderr,
không thay HOME. Exit 1 là chủ đích: negative control không bao giờ cấp chứng nhận
cách ly, kể cả khi trả về signed-out. Exit 2 báo không chạy được preflight. Native
có thể tự ghi log ở vùng dữ liệu gốc. Script không phải lệnh sản phẩm của AIS.

Bằng chứng máy hiện tại: `test-results/antigravity/native-negative-controls.json`
(ignored). Unit test của probe dùng fixture, không xác thực Google.

Trước khi bật adapter cần đủ bằng chứng:

1. CLI tương tác và mọi command native dùng cùng root riêng khi HOME không đổi;
   root rỗng không fallback tài khoản mặc định.
2. OAuth chính thức ghi credential vào root riêng; mặc định và phiên đang chạy
   không đổi account. Settings, skills, hooks, MCP được bảo toàn.
3. Hai tài khoản thật khác nhau chạy đồng thời; chọn/relogin/remove/restart/crash
   không làm phiên cũ đổi root hoặc account.
4. Refresh do native thực hiện ở đúng root, không nhập/xóa/ghi credential dùng chung.
5. Có kiểm tra tương thích để native upgrade không âm thầm bỏ qua cơ chế cách ly.

Hiện chưa đạt cổng 1; không tuyên bố đã kiểm thử thành công các cổng sau.
