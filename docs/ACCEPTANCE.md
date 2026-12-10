# Báo cáo nghiệm thu AIS 0.1.0-rc9

Ngày: **2026-12-10**, múi giờ Asia/Ho_Chi_Minh. Bằng chứng RC7 ngày
2026-12-09 và RC8 được giữ theo nhãn từng mục.

**Kết luận: có bản RC chạy được; chưa nghiệm thu đầy đủ toàn bộ yêu cầu gốc.**
Không đánh đồng test fixture với OAuth thật hay cross-build với chạy thật.

## Sản phẩm đã tạo

- Go CLI single binary, không dependency module ngoài standard library.
- Các command đã chốt, menu số đơn giản, adapter Codex/Claude và Antigravity macOS 1.5.27.
  Native agy account root dùng `--app_data_dir` và file-token mode.
- Menu chọn tài khoản theo nhóm provider, đánh dấu lựa chọn hiện tại; `ais ls`
  gọn hơn và `ais list` là bí danh. Chi tiết AI đã cài nằm trong `ais doctor`.
- Terminal menu hỗ trợ ↑/↓, Enter, số, q/Ctrl-C; màu chỉ bật trên TTY hỗ trợ và
  có thể tắt bằng NO_COLOR. Pipe hoặc nền tảng chưa hỗ trợ giữ menu số.
- Filesystem/JSON riêng tư, writer lock, fsync + atomic rename, chống path traversal,
  từ chối state hỏng/oversized và profile root symlink.
- Fresh-root login/re-login; switch chỉ cập nhật lựa chọn. Root cũ được giữ lại;
  nested native CLI kế thừa tài khoản phiên cha kể cả sau đổi lựa chọn hoặc rm.
- Shim thay thế tiến trình bằng CLI thật trên macOS/Linux; không proxy, agent server,
  background service, auto-rotation, quota API trực tiếp hay model request của AIS.
- `ais usage` hỏi hạn mức bằng `agy usage --json` trên từng root Antigravity đã
  đăng ký; không đọc nội dung credential, không lưu quota, không đổi lựa chọn.
  CLI native có thể liên hệ Google và tự refresh token. RC9 dùng bảng gọn với
  cột hạn mức 5 giờ/tuần, reset ngắn gọn, tô màu chỉ trên TTY và `NO_COLOR`.
- Installer/uninstaller local, shell integration cho zsh/bash/POSIX PATH, tài liệu
  dọn dữ liệu/Keychain bằng native logout sau khi đóng mọi phiên.
- `ais ls`/`doctor` quét CLI AI đã biết trên PATH và app AI đã biết; tài khoản
  `agy2`–`agy6` cũ được liên kết bằng tên thư mục native, không sao chép token.
- Binary macOS arm64/amd64, Linux arm64/amd64, Windows amd64/arm64; SHA256SUMS.
- Gói macOS Universal `tar.gz` chứa binary Intel/ARM64, script cài/gỡ và hướng dẫn;
  cài offline vào thư mục người dùng và tự thêm một dòng AIS vào shell startup.
  Gỡ cài đặt xóa dòng này, giữ nguyên các dòng khác và CLI gốc.

## Kiểm chứng tự động

| Hạng mục | Kết quả / phạm vi bằng chứng |
|---|---|
| Unit + race | `go test -race ./...` PASS; storage, concurrent updates, adapters, menu, diagnostics, rollback, permissions, oversized/invalid JSON, credential exclusion |
| E2E macOS ARM64 | 21 kịch bản subprocess PASS với fixture CLI, gồm phím ↑/↓, màu/NO_COLOR, khôi phục Terminal, liên kết `agy2`, giữ token khi `rm` và usage nhiều profile |
| E2E macOS Intel | 21 kịch bản subprocess PASS trên binary amd64 qua Rosetta; không phải máy Intel vật lý |
| Crash recovery | Kill login không commit; kill writer không để JSON dở; kernel lock được giải phóng sau crash |
| Đồng thời | Hai fixture account/root giữ độc lập khi switch/re-login/rm; nested launch giữ root của phiên cha |
| CLI transport | Giữ argv (space/quote/ký tự shell/empty argument), stdin, cwd, HOME, PID qua exec, SIGTERM và exit code |
| Cài/gỡ | Chạy lặp installer; đường dẫn có space và dấu nháy; zsh/bash; checksum native executable không đổi |
| Bảo mật | Từ chối path traversal/symlink/public state, credential overrides đã biết; không lộ giá trị secret trong lỗi |
| Fuzz | 758.492 lượt chạy trong khoảng 5 giây cho registry validation, không lỗi; không thay thế security audit toàn diện |
| Static checks | `go vet ./...`, golangci-lint v2.7.2 và `git diff --check` PASS |
| Coverage | Gộp unit + subprocess từ build instrumented mới bằng `make coverage`; 80,1% statement coverage cho core; 100% main, kết quả ở `test-results/coverage.out` |
| Cross-build | 6 target thành công, CGO_ENABLED=0; Linux/Windows chưa chạy runtime |
| Đóng gói macOS | Gói Universal được giải nén, kiểm tra hai kiến trúc, cài và gỡ offline trong HOME tạm; native CLI và dữ liệu tài khoản fixture còn nguyên |
| Usage RC8 | Unit test parser JSON, dữ liệu lỗi và chặn native stderr chứa secret; E2E đọc managed và linked profile, state/token fixture không đổi |
| Giao diện RC9 | Unit test bảng <=82 cột với dữ liệu mẫu, trạng thái active và ba màu mức quota; E2E TTY có ANSI, `NO_COLOR` và pipe không có ANSI |

E2E fixture tạo dữ liệu **FIXTURE-NOT-A-REAL-TOKEN**, không sử dụng dịch vụ AI.
Coverage của đường exec thành công không được Go flush trước thay thế process;
PID/output/signal của đường này được kiểm tra bằng subprocess riêng.

## Kiểm chứng với CLI thật

Máy kiểm tra: macOS ARM64; Go 1.25.2; Codex 0.172.0; Claude Code 2.1.334;
Antigravity agy 1.5.27.

- Native status trong root mới/rỗng: Codex và Claude đều báo chưa đăng nhập,
  không tự lấy tài khoản mặc định. Chỉ đây là bằng chứng local isolation ban đầu.
- **Codex `work`: OAuth thật đã hoàn tất với sự tham gia của người dùng.** CLI
  báo `Successfully logged in`; AIS commit profile; `ais doctor --auth` kiểm tra
  native status và nhận đúng phương thức ChatGPT. Không gọi model hoặc quota API.
- **Claude `max01`: bị chặn do chưa có tài khoản đủ điều kiện.** Người dùng xác nhận
  hiện chưa có tài khoản Claude để đăng nhập. Trang OAuth chính thức hiển thị yêu
  cầu gói Pro/Max/Ultra; không mua gói và không tạo API key. Phiên OAuth mới đã hủy,
  AIS không commit profile Claude. Một phiên OAuth cũ còn chờ vì công cụ từ chối
  thao tác đóng phiên (yêu cầu phê duyệt không khả dụng).
- So sánh `--help` native với qua AIS cho codex/claude/agy: stdout, stderr và exit
  code khớp. Hash các file auth/config gốc trước/sau **phép kiểm tra help** không đổi.
  Kết quả JSON ở `test-results/native-help.json`; không lưu hash/token trong báo cáo.
- **Antigravity:** người dùng đã có các launcher `agy`, `agy2`–`agy7`.
  `agy2`/`agy3` dùng `--app_data_dir` và file-token mode. Kiểm chứng native
  `models` xác nhận hai thư mục token riêng; root mới rỗng báo chưa đăng nhập,
  không lấy credential mặc định. AIS adapter dùng chính cờ này, với root dưới
  `~/.ais/profiles/<id>`. Đã OAuth thật hai profile AIS, native
  status xác nhận và identity field khác nhau; hai metadata process chạy đồng
  thời. Chưa xong interactive onboarding hoặc quan sát refresh lâu dài. [Bằng chứng](ANTIGRAVITY.md).
- **Quét và liên kết launcher cũ:** AIS tìm thấy 18 CLI/app AI trên máy; năm
  launcher `agy2`–`agy6` có file token riêng. Thư mục chứa token ban đầu là 755,
  đã siết về 700 trước khi liên kết. Cả năm profile qua `doctor --auth`; metadata
  AIS chỉ chứa tên app-data-dir và không có token copy. `agy7` không có token nên
  chỉ được hiển thị, không được đăng ký như tài khoản.
- **Usage RC8:** `agy 1.5.27 usage --json` được kiểm tra trên máy thật. Binary
  RC8 đã cài đọc hạn mức thành công cho bảy profile Antigravity (`agy2`–`agy6`,
  `google01`, `google02`), thoát mã 0; `state.json` giống byte trước/sau phép
  kiểm tra. Không kiểm chứng được usage Claude vì chưa có tài khoản; Codex và
  Claude chỉ hiển thị trạng thái chưa hỗ trợ, không nội suy từ API billing.
- **Giao diện RC9:** binary đã cài đọc đủ bảy profile thật, thoát mã 0 và không
  đổi `state.json`. Trên PTY với `TERM=xterm-256color` và không đặt `NO_COLOR`,
  output có màu tiêu đề, provider và mức quota; khi đặt `NO_COLOR=1`, output
  không có ANSI. Bảng thực tế hiển thị mỗi nhóm model trên một dòng.

## Dung lượng và tốc độ quan sát

Binary macOS ARM64 khoảng **2,7 MiB**; Intel khoảng **2,8 MiB**. Không có runtime
Go hoặc thư viện ngoài phải cài trên máy chạy. Settings snapshot được tính riêng,
có thể đến 128 MiB/profile; root retained không được tự động xóa.

Đo lại 30 lần với rc3 trên máy hiện tại: median `--version` khoảng **5,4 ms**,
`ls` quét 18 CLI/app khoảng **10,8 ms** (bao gồm spawn từ Python). Đây là phép đo
máy này, không phải cam kết latency/RAM trên mọi máy. Số RSS 4,35 MiB và JSON ở
`test-results/performance.json` thuộc phép đo rc2 trước khi thêm phần quét.

## Vòng sửa lỗi có test tái hiện

1. Tránh recursion khi hai cài đặt AIS cùng xuất hiện trên PATH.
2. Phân biệt trạng thái Claude `claude.ai` với các auth method khác.
3. Từ chối JSON thiếu version/null thay vì reset ngầm về default.
4. Dùng revision để pending add không ghi đè thao tác chọn default đồng thời.
5. Không coi Codex API-key status là bằng chứng OAuth.
6. Chặn Claude settings/project env hoặc apiKeyHelper phá cách ly.
7. Từ chối state vượt giới hạn kích thước.
8. Doctor báo lỗi khi đã có profile nhưng native executable biến mất.
9. Native CLI con giữ managed root của phiên cha sau khi lựa chọn global đổi.

Có review độc lập cho kiến trúc/bảo mật; các phát hiện quan trọng đã được sửa hoặc
nêu rõ giới hạn (native custom provider routing/managed policies vẫn do native quyết định).

## Các cổng nghiệm thu còn mở

- Có tài khoản Claude đủ điều kiện rồi hoàn tất OAuth thật và kiểm tra native status.
- Chứng minh đồng thời với **hai tài khoản thật khác nhau** cho mỗi provider;
  bài test hiện tại chứng minh hai root bằng fixture, chưa chứng minh upstream identity.
- Quan sát token refresh/expiration thật. AIS giao toàn bộ refresh cho native CLI;
  không sửa expiry/token để giả lập thành công và không tự gửi model request có phí.
- Interactive onboarding Antigravity và refresh native dài hạn còn chờ nghiệm thu.
- Runtime/security/ACL/console acceptance Linux và Windows; máy Intel vật lý nếu cần.
- Dọn credential là thao tác offline có chủ đích, không tự logout/xóa root đang dùng.

Do các cổng trên còn mở, không gọi RC này là sản phẩm đã nghiệm thu hoàn chỉnh.

## Tái chạy

```sh
make test
make vet
make lint
make coverage
make release
make package-check
AIS_TEST_BINARY="$PWD/dist/ais-darwin-amd64" python3 tests/e2e.py
```

`make lint` cần tool dev được hướng dẫn trong README. Không có pipeline trả phí,
remote push, deployment cloud, hoặc request suy luận trong quá trình nghiệm thu này.

## Kiểm tra bổ sung Antigravity

Phép thử cũ đã dùng sai cờ cho CLI tương tác. Launcher đang hoạt động của người
sử dụng chỉ ra `--app_data_dir`; negative control mới với cờ đó trả trạng thái
chưa đăng nhập trong root rỗng. Hai launcher có token file riêng. AIS adapter đã
được triển khai với guard môi trường, phiên bản, file mode, và E2E fixture cho
đồng thời/rollback/argv. OAuth thật hai profile AIS đã hoàn tất; fixture chỉ chứng minh phần điều phối.
