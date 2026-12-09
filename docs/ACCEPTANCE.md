# Báo cáo nghiệm thu AIS 0.1.0-rc1

Ngày: **2026-12-09**, múi giờ Asia/Ho_Chi_Minh.

**Kết luận: có bản RC chạy được; chưa nghiệm thu đầy đủ toàn bộ yêu cầu gốc.**
Không đánh đồng test fixture với OAuth thật hay cross-build với chạy thật.

## Sản phẩm đã tạo

- Go CLI single binary, không dependency module ngoài standard library.
- Các command đã chốt, menu số đơn giản, adapter Codex/Claude và adapter agy
  từ chối managed switching khi chưa chứng minh được cách ly.
- Filesystem/JSON riêng tư, writer lock, fsync + atomic rename, chống path traversal,
  từ chối state hỏng/oversized và profile root symlink.
- Fresh-root login/re-login; switch chỉ cập nhật lựa chọn. Root cũ được giữ lại;
  nested native CLI kế thừa tài khoản phiên cha kể cả sau đổi lựa chọn hoặc rm.
- Shim thay thế tiến trình bằng CLI thật trên macOS/Linux; không proxy, agent server,
  background service, auto-rotation, quota API hay model request của AIS.
- Installer/uninstaller local, shell integration cho zsh/bash/POSIX PATH, tài liệu
  dọn dữ liệu/Keychain bằng native logout sau khi đóng mọi phiên.
- Binary macOS arm64/amd64, Linux arm64/amd64, Windows amd64/arm64; SHA256SUMS.

## Kiểm chứng tự động

| Hạng mục | Kết quả / phạm vi bằng chứng |
|---|---|
| Unit + race | `go test -race ./...` PASS; storage, concurrent updates, adapters, menu, diagnostics, rollback, permissions, oversized/invalid JSON, credential exclusion |
| E2E macOS ARM64 | 14 kịch bản subprocess PASS với fixture CLI |
| E2E macOS Intel | 14 kịch bản subprocess trên binary amd64 qua Rosetta; không phải máy Intel vật lý |
| Crash recovery | Kill login không commit; kill writer không để JSON dở; kernel lock được giải phóng sau crash |
| Đồng thời | Hai fixture account/root giữ độc lập khi switch/re-login/rm; nested launch giữ root của phiên cha |
| CLI transport | Giữ argv (space/quote/ký tự shell/empty argument), stdin, cwd, HOME, PID qua exec, SIGTERM và exit code |
| Cài/gỡ | Chạy lặp installer; đường dẫn có space và dấu nháy; zsh/bash; checksum native executable không đổi |
| Bảo mật | Từ chối path traversal/symlink/public state, credential overrides đã biết; không lộ giá trị secret trong lỗi |
| Fuzz | 758.492 lượt chạy trong khoảng 5 giây cho registry validation, không lỗi; không thay thế security audit toàn diện |
| Static checks | `go vet ./...`, golangci-lint v2.7.2 và `git diff --check` PASS |
| Coverage | Gộp unit + subprocess từ build instrumented mới bằng `make coverage`; 80,5% statement coverage cho core; 100% main, kết quả ở `test-results/coverage.out` |
| Cross-build | 6 target thành công, CGO_ENABLED=0; Linux/Windows chưa chạy runtime |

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
- **Antigravity:** đã mở native agy 1.5.27; CLI nạp đăng nhập sẵn có và hiển thị
  tài khoản Google AI Pro tại màn hình làm việc. Không gửi prompt/model request,
  không logout/chuyển tài khoản dùng chung, không kích hoạt OAuth mới. Đây là bằng
  chứng native sign-in hoạt động, chưa chứng minh cách ly nhiều tài khoản. AIS chưa
  can thiệp Keychain và chưa hỗ trợ `ais agy google01`. Các thử nghiệm cách ly tiếp
  theo với biến môi trường riêng đều chưa đạt; xem [báo cáo Antigravity](ANTIGRAVITY.md).

## Dung lượng và tốc độ quan sát

Binary macOS ARM64 khoảng **2,63 MiB**; Intel khoảng **2,73 MiB**. Không có runtime
Go hoặc thư viện ngoài phải cài trên máy chạy. Settings snapshot được tính riêng,
có thể đến 128 MiB/profile; root retained không được tự động xóa.

Đo 30 lần mỗi lệnh trên máy hiện tại: median `--version` khoảng **6,9 ms**, `ls`
trên state rỗng khoảng **7,1 ms** (bao gồm spawn từ Python). `/usr/bin/time -l`
đo maximum RSS khoảng **4,35 MiB** cho `--version`. Đây là phép đo máy này, không
phải cam kết latency/RAM trên mọi máy. JSON ở `test-results/performance.json`.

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
- Có cơ chế cách ly credential/refresh Antigravity đủ bằng chứng trước khi bật adapter.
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
AIS_TEST_BINARY="$PWD/dist/ais-darwin-amd64" python3 tests/e2e.py
```

`make lint` cần tool dev được hướng dẫn trong README. Không có pipeline trả phí,
remote push, deployment cloud, hoặc request suy luận trong quá trình nghiệm thu này.

## Kiểm tra bổ sung Antigravity

Negative controls trên 1.5.27: năm tổ hợp biến môi trường cho `models` đều exit 0
và không tạo file trong root riêng; cờ thư mục ngoài ACP bị từ chối. Hai phiên CLI
tương tác vẫn tự nhận account mặc định. Kết quả này chặn việc bật adapter.

Bổ sung guard ngay tại authenticate/status của adapter, doctor báo lỗi profile
không được hỗ trợ, và gỡ đăng ký an toàn để khôi phục passthrough. Có test hồi quy
và kiểm tra độc lập. `make test` PASS: Go race, 14 E2E và 5 test fixture cho
công cụ probe. Vet/lint PASS (0 issue); build đủ sáu target. Coverage gộp core
80,5%. Công cụ probe không chạy trong make test, không gọi xác thực thật từ test fixture.
Không có OAuth Antigravity tài khoản thứ hai hoặc refresh nhiều tài khoản được nghiệm thu.
