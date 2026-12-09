# Antigravity trên AIS — 2026-12-09

Người dùng đã chỉ ra các launcher `agy`, `agy2`–`agy7` đang có trên máy.
`agy2`–`agy7` là script nhỏ gọi cùng binary chính thức với
`--app_data_dir=antigravity-cli-2` hoặc `-3` và đặt
`AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1`. AIS trước đây thử sai cờ
`--app-data-dir` ở CLI tương tác và chỉ thử biến thư mục; kết luận chặn toàn bộ
Antigravity từ các phép thử đó là quá rộng.

## Bằng chứng mới

- `agy 1.5.27` trên macOS ARM64: `--app_data_dir=<tên mới> models` với file mode
  trả mã 1 và báo chưa đăng nhập. Thư mục riêng không có token.
- Biến thể `--app_data_dir=../.ais-agy-path-.../native-data` cũng trả chưa đăng nhập
  và tạo dữ liệu ở root riêng ngoài `~/.gemini`. Không đổi `HOME`.
- `agy2 models` và `agy3 models` trả mã 0. Log native tương ứng chỉ đến
  `~/.gemini/antigravity-cli-2` và `-3`, xác nhận force-file. Cả hai thư mục có
  `antigravity-oauth-token` mode 0600. Ba file mặc định/2/3 khác nhau về byte;
  không in nội dung hoặc digest. Khác byte chưa đủ chứng minh ba Google identity.
- Các phép thử biến `ANTIGRAVITY_GEMINI_DIR`, `GEMINI_HOME` hoặc
  `--app-data-dir` trước đó vẫn thất bại như đã ghi; chỉ kết luận rằng **những cách
  đó** không cô lập CLI tương tác.

Metadata `models` có thể liên hệ Google và làm native refresh credential; không có
prompt/model inference trong test. Sau phép thử ban đầu, người dùng đã hoàn tất
OAuth chính thức cho hai profile AIS `google01` và `google02`; native status xác
nhận cả hai và identity field khác nhau. Chưa quan sát refresh lâu dài.

## Cách AIS dùng cơ chế này

`ais add agy <name>` tạo root private `~/.ais/profiles/<id>`, copy
`settings.json` sau khi chặn trường xác thực và `keybindings.json`, rồi gọi login chính thức
`agy acp --login` với app-data-dir dẫn tới root đó. Sau khi native tạo file token
mode 0600 và `agy --app_data_dir=<root-relative-to-~/.gemini> models` thành công,
AIS mới commit profile. Dữ liệu mặc định và các launcher `agy2`/`agy3` không bị
đổi. Không sao chép token. `ais agy <name>` chỉ đổi lựa chọn; shim `agy` sau đó
`exec` binary gốc với cờ root trước argv của người dùng. `HOME`, cwd và giao diện
CLI nguyên bản vẫn giữ. Native CLI tự refresh file.

AIS chỉ bật chế độ này trên macOS với đúng `agy 1.5.27`; mỗi lần khởi chạy profile
đều kiểm tra phiên bản. Môi trường API-key/ADC và cờ thư mục có thể trỏ sang tài
khoản khác bị từ chối. `AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1` và tắt auto-update
được đặt cho phiên managed. Root cũ được giữ sau `login` hoặc `rm` để phiên đang
chạy tiếp tục dùng. `ais agy default` trả về native default.

Không có proxy, server AIS hay tự động luân chuyển. ACP chỉ được dùng cho lệnh
login ngắn hạn; phiên tương tác sau đó là `agy` gốc.

## Giới hạn nghiệm thu

- `make test` dùng fixture để xác nhận đường dẫn, argv, rollback, đồng thời và
  chặn override. Fixture không chứng minh OAuth Google hoặc refresh upstream.
- **Đã OAuth thật hai profile AIS** `google01` và `google02` với người dùng hoàn tất
  trang Google chính thức. AIS commit sau khi file mode 0600 và native `models`
  xác nhận. `doctor --auth` PASS cho cả hai.
- Trường identity trong token native của hai profile khác nhau; chỉ so sánh
  trong bộ nhớ, không lưu email/token/digest vào báo cáo. Hai tiến trình metadata
  native được khởi chạy song song, đều exit 0 và dùng root riêng.
- Phiên tương tác hiện còn ở onboarding của CLI gốc: màu giao diện và quyết định
  về điều khoản/chia sẻ dữ liệu cần người dùng tự chọn. Chưa nghiệm thu hai phiên
  tương tác đã hoàn tất onboarding chạy đồng thời.
- Chưa đo refresh native sau khi token hết hạn; không sửa expiry/token để giả lập.
- Kiểm tra shim `agy models` qua AIS: log native chỉ đúng root riêng và file mode;
  ba file token của `agy`, `agy2`, `agy3` không đổi trước/sau phép kiểm tra.
- `ais ls` đã nhận diện 18 CLI/app AI trên máy. Sau khi siết quyền các thư mục
  native từ 755 xuống 700, `agy2`–`agy6` được liên kết vào AIS qua metadata tên
  thư mục; không file token nào được chép vào AIS. `doctor --auth` xác nhận native
  status cho cả năm profile cũ. `agy7` chưa có token nên chỉ hiển thị là đã cài.
  Liên kết không tác động đến `agyN` launcher gốc; `ais rm` chỉ bỏ đăng ký AIS.
- Linux/Windows chưa được runtime kiểm chứng cho adapter này nên vẫn chặn.
- Thay phiên bản agy sẽ chặn profile managed cho tới khi được kiểm chứng lại.

Nguồn: [tài liệu Google về ACP login](https://antigravity.google/docs/cli/acp/),
[issue upstream về file/Keychain refresh](https://github.com/google-antigravity/antigravity-cli/issues/2030),
[T3 Code về thay đổi biến force-file](https://github.com/pingdotgg/t3code/issues/41973).
Negative controls có thể tái lập bằng `tests/native_agy_probe.py`; script luôn
để `isolation_certified=false` vì metadata đơn lẻ không đủ nghiệm thu.
