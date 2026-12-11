<div align="center">
  <img src="desktop/build/appicon.png" alt="AIS Logo" width="88" />
  <h1>AIS — AI Switch</h1>
  <p><strong>Chuyển đổi tài khoản & theo dõi hạn mức trực tiếp cho Codex CLI, Claude Code và Antigravity</strong></p>

  <p>
    <a href="https://github.com/newlife211199/ais/actions/workflows/ci.yml"><img src="https://github.com/newlife211199/ais/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
    <a href="https://github.com/newlife211199/ais/releases"><img src="https://img.shields.io/github/v/release/newlife211199/ais?include_prereleases&label=release" alt="Release" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="License: MIT" /></a>
    <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.25%2B-00ADD8.svg" alt="Go Version" /></a>
  </p>

  <p>
    <a href="README.md">English</a> · <a href="README.vi.md">Tiếng Việt</a> ·
    <a href="#demo-cli">Demo CLI</a> · <a href="#ais-desktop-tùy-chọn">AIS Desktop</a> · <a href="#cài-nhanh-trên-macos">Cài đặt</a>
  </p>
</div>

CLI Go nhỏ gọn để chọn tài khoản rồi tiếp tục dùng `codex`, `claude`, `agy` như
bình thường, đi kèm ứng dụng **AIS Desktop** siêu nhẹ (Wails v3 + Vanilla TypeScript).
Một binary CLI, thư viện chuẩn Go, JSON và filesystem local. Không proxy,
database, telemetry, server hoặc background service cho CLI.

**Trạng thái: release candidate (`0.1.0-rc9`), chưa nghiệm thu toàn bộ ba provider.** Codex,
Claude Code và Antigravity có adapter cách ly. Antigravity mới kiểm chứng ranh giới
thư mục trên macOS/agy 1.5.27; OAuth thật của hai profile AIS đã được xác nhận; onboarding tương tác và refresh
dài hạn còn chờ nghiệm thu. Bằng chứng cụ thể ở
[ACCEPTANCE.md](docs/ACCEPTANCE.md).

Xem [kết quả kiểm thử Antigravity 1.5.27](docs/ANTIGRAVITY.md) và các giới hạn
nghiệm thu live.

## Demo CLI

Menu tương tác bằng phím mũi tên, kiểm tra hạn mức song song (`ais usage`) và chọn nhanh tài khoản còn nhiều quota nhất (`ais codex --best`):

<p align="center">
  <img src="docs/screenshots/cli-demo.gif" alt="AIS CLI Demo — menu tương tác, bảng quota song song và --best" width="760" />
</p>

## AIS Desktop (Tùy chọn)

<p align="center">
  <img src="docs/screenshots/desktop-tour.gif" alt="AIS Desktop Tour — Compact Dark, Compact Light và Mini Mode" width="760" />
</p>

<details>
<summary><strong>Xem ảnh chụp độ phân giải gốc (Dark & Light)</strong></summary>

| Compact Mode (Dark) | Compact Mode (Light) |
| :---: | :---: |
| ![AIS Desktop Compact Dark](docs/screenshots/compact-dark.png) | ![AIS Desktop Compact Light](docs/screenshots/compact-light.png) |

| Mini Mode (Dark) | Mini Mode (Light) |
| :---: | :---: |
| ![AIS Desktop Mini Dark](docs/screenshots/mini-dark.png) | ![AIS Desktop Mini Light](docs/screenshots/mini-light.png) |

</details>

AIS Desktop dùng chung `ais/core` với CLI, hỗ trợ Compact Mode (`420 × 480`), Mini Mode (`300 × 195`, Always-on-Top), icon trên thanh menu, đồng bộ real-time với CLI qua `fsnotify`, và cảnh báo hạn mức. Xem thêm [docs/DESKTOP_GUIDE.md](docs/DESKTOP_GUIDE.md) và [docs/DESKTOP_BUILD.md](docs/DESKTOP_BUILD.md).

## Cài nhanh trên macOS

Gói Universal chứa một binary chạy trên Apple Silicon và Intel. Không cần Go,
quyền quản trị hay kết nối mạng khi cài. Tạo gói trên máy build bằng `make package`;
file phát hành là `dist/ais-macos-universal-0.1.0-rc9.tar.gz`.

```sh
tar -xzf ais-macos-universal-0.1.0-rc9.tar.gz
cd ais-macos-universal-0.1.0-rc9
sh install.sh
```

Script cài lấy binary ngay trong gói, giữ nguyên CLI gốc và dữ liệu tài khoản.
**Mở Terminal mới** rồi chạy `ais doctor`. Bộ cài tự thêm một dòng có đánh dấu
vào `~/.zshrc` (hoặc startup file của bash); không cần tự chạy `source`.
Gỡ bằng `sh uninstall.sh` từ thư mục đã giải nén; script xóa đúng dòng AIS đã
thêm. Dữ liệu `~/.ais` được giữ lại để tránh ảnh hưởng phiên đang chạy. Gói local
này chưa được Apple ký hoặc notarize.

## Cài đặt từ source trên macOS / Linux

Cần CLI chính thức đã được cài độc lập. Baseline đã kiểm tra: Codex >= 0.172.0,
Claude Code >= 2.1.334. Build cần Go >= 1.25; chạy binary không cần Go.

```sh
make build
sh scripts/install.sh ./dist/ais
```

Mở Terminal mới để dùng `ais`. Installer tự cấu hình shell startup, không sửa
executable gốc hay tài khoản mặc định. Có thể
đổi thư mục cài bằng `AIS_INSTALL_DIR=/absolute/path`. Nếu đã có alias/function
trùng tên, kiểm tra `type -a ais codex claude agy`: alias/function có thể chạy trước
PATH. Gỡ alias theo cấu hình riêng của bạn nếu muốn dùng AIS.

## Cài đặt trên Windows (PowerShell, Thử nghiệm)

Cần cài đặt độc lập các CLI chính thức (`.exe`).

**Cách 1: Dùng bản dựng sẵn (không cần cài Go)**

Tải `ais-windows-amd64.exe` (hoặc `ais-windows-arm64.exe` cho Windows ARM64) từ [GitHub Releases](https://github.com/newlife211199/ais/releases). Nếu đã clone repo, chạy script cài local:

```powershell
powershell -ExecutionPolicy Bypass -File scripts\install.ps1 .\ais-windows-amd64.exe
```

Hoặc cài thủ công trong PowerShell mà không cần clone repo (tạo NTFS hardlink shim không cần quyền Administrator và thêm `%LOCALAPPDATA%\ais\bin` lên đầu User `PATH`):

```powershell
$binDir = "$env:LOCALAPPDATA\ais\bin"
New-Item -ItemType Directory -Path $binDir -Force | Out-Null
Copy-Item .\ais-windows-amd64.exe "$binDir\ais.exe" -Force
foreach ($name in "codex.exe", "claude.exe", "agy.exe") {
    New-Item -ItemType HardLink -Path "$binDir\$name" -Target "$binDir\ais.exe" -Force | Out-Null
}
$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
[Environment]::SetEnvironmentVariable("Path", "$binDir;$userPath", "User")
```

**Cách 2: Build & cài từ source trên Windows**

Yêu cầu **Go >= 1.25**:

```powershell
go build -trimpath -ldflags="-s -w -X ais/internal/ais.Version=0.1.0-rc9" -o dist\ais.exe .\cmd\ais
powershell -ExecutionPolicy Bypass -File scripts\install.ps1 .\dist\ais.exe
```

Mở **Terminal mới** và chạy `ais doctor`. Có thể đổi thư mục cài bằng `$env:AIS_INSTALL_DIR = "C:\path\to\ais"`. Dùng `where.exe ais codex claude` để xác nhận `%LOCALAPPDATA%\ais\bin` đứng trước thư mục chứa CLI `.exe` gốc.

> **Lưu ý trên Windows:** Các shim (`codex.exe`, `claude.exe`) bắt buộc phải là hardlink hoặc symlink tới `ais.exe` (không copy thành file độc lập). Bản Windows đang ở mức thử nghiệm (ACL, console/signals và E2E chưa được chứng nhận; CLI dùng menu số; profile `agy` chỉ hỗ trợ trên macOS).

### Build AIS Desktop trên Windows (Thử nghiệm)

Yêu cầu **Go >= 1.25**, **Node.js >= 20**, trình biên dịch C (MinGW hoặc MSVC) và WebView2 runtime:

```powershell
cd desktop\frontend; npm ci; npx tsc --noEmit; npm run build; cd ..
$env:CGO_ENABLED = "1"
go build -tags production -trimpath -buildvcs=false -ldflags="-w -s -H windowsgui -X main.Version=0.1.0-rc9" -o bin\ais-desktop.exe .
```

File kết quả nằm tại `desktop\bin\ais-desktop.exe`. Xem thêm [docs/DESKTOP_BUILD.md](docs/DESKTOP_BUILD.md) và [docs/DESKTOP_GUIDE.md](docs/DESKTOP_GUIDE.md).

## Sử dụng

```sh
ais                       # Menu chọn tài khoản và vào luôn CLI tương ứng
ais add                   # Chọn provider, đặt tên, OAuth chính thức
ais ls [--json]           # `ais list` cũng dùng được; `--json` cho script
ais rename                # Đổi tên tài khoản đã có (`ais mv` cũng dùng được)
ais rm                    # Chọn tài khoản để gỡ khỏi danh sách
ais login                 # Đăng nhập lại trong vùng xác thực mới
ais doctor [--auth] [--json]  # Chẩn đoán local, không đọc/in token
ais usage [--json]        # Hạn mức Antigravity, Codex & Claude cho từng profile/default
ais gc [--yes] [--logout] [--json]  # Kiểm tra / dọn thư mục retained roots cũ
ais current [provider] [--json]     # In profile đang active (ưu tiên .aisrc nếu có)
ais run <provider> <name> -- ...    # Chạy 1 phiên CLI với profile riêng không đổi state global
ais env <provider> [name] [--json]  # In lệnh export/unset môi trường cho shell
ais pin <provider> <name>           # Ghim profile vào file .aisrc của thư mục dự án
ais unpin <provider>                # Gỡ ghim provider khỏi .aisrc
ais sync <provider> <target|--all>  # Đồng bộ config/skills/hooks an toàn (hỗ trợ --dry-run, --force, --only)
ais completion <zsh|bash> # Sinh script shell completion cho zsh hoặc bash

ais codex [name|--best]    # Menu chọn profile Codex hoặc chọn nhanh quota cao nhất
ais claude [name|--best]   # Menu chọn profile Claude hoặc chọn nhanh quota cao nhất
ais agy [name|--best]      # Menu chọn profile Antigravity hoặc chọn nhanh quota cao nhất

ais add codex work
ais add claude max01
ais codex work
ais claude max01
ais add agy google01
ais agy google01
ais add agy agy2          # Liên kết launcher agy2 cũ, không chép token
ais agy agy2              # Chuyển sang tài khoản cũ đã liên kết
ais add codex acc2 --from ~/.codex-account-b  # Liên kết thư mục CODEX_HOME có sẵn
ais add claude c2 --from ~/.claude-work       # Liên kết thư mục CLAUDE_CONFIG_DIR có sẵn

codex                     # CLI gốc, nguyên argv/terminal/cwd/exit status
claude
agy                       # CLI gốc với profile đã chọn
```

Trong Terminal, menu `ais` hỗ trợ ↑/↓, Enter, gõ số để chọn nhanh, cùng nhóm
`ACTIONS` và phím tắt `u` (xem usage rồi quay lại hoặc refresh bằng `r`),
`a` (thêm tài khoản), `m` (quản lý: đổi tên/đăng nhập lại/gỡ/doctor), `q`/Ctrl-C
để thoát. Provider có màu riêng, dòng được trỏ tới được tô nổi, tài khoản hiện
tại có nhãn `active`. Đặt `NO_COLOR=1` để tắt màu. Khi pipe/redirect, AIS dùng
menu số dạng văn bản; Windows tiếp tục dùng menu số trong bản thử nghiệm.

`ais usage` hỏi hạn mức trực tiếp từ CLI chính thức cho **từng profile đã đăng ký, tài khoản `Original CLI` và tài khoản liên kết** của **Antigravity** (`agy usage --json`), **Codex** (`codex app-server --stdio`), và **Claude Code** (kết hợp cache `statusLine` + PTY `/usage` cô lập qua chính `claude` CLI). Lệnh hiển thị phần trăm còn lại
theo nhóm model và cửa sổ 5 giờ/tuần, cùng giờ đặt lại nếu CLI cung cấp. Lệnh
có bảng gọn cho từng tài khoản; trong Terminal có màu theo mức còn lại và dấu
`*` ở tài khoản đang chọn. `NO_COLOR=1` hoặc chuyển output ra file sẽ dùng bảng
không màu; dùng `ais usage --json` khi cần xuất dữ liệu cho script.

Lệnh có thể để CLI gốc tự refresh phiên đăng nhập khi kiểm tra; AIS không đọc token, không gọi HTTP trực tiếp, không chuyển tài khoản, không gửi prompt suy luận và không in token. Profile lỗi được
ghi `unavailable` và lệnh trả mã lỗi. Các AI khác chưa có adapter usage sẽ ghi
rõ `unavailable`; số 0 không có nghĩa là hết hạn mức. Hạn mức
gói đăng ký và chi phí API là hai loại dữ liệu khác nhau, không cộng chung.
Nguồn dữ liệu: [lệnh `agy usage --json` chính thức](https://antigravity.google/docs/cli/commands/usage/), `codex app-server --stdio` (`account/rateLimits/read`), và `claude` (`statusLine` telemetry / `/usage` qua PTY).

Các dạng không tương tác: `ais login codex work`, `ais rename agy agy2 work`, `ais mv codex work office`, `ais rm claude max01`.
Tên profile: 1–48 ký tự chữ thường, số, `-`, `_`; bắt đầu bằng chữ/số.
`default` được dành riêng để trở về cấu hình gốc:

```sh
ais codex default
ais claude default
ais doctor --auth         # Hỏi trạng thái local từ CLI chính thức
```

Thêm profile thành công chọn nó nếu provider chưa có lựa chọn và không có thao tác
đổi lựa chọn xảy ra trong lúc đăng nhập. CLI không tự đổi tài khoản khi chạm quota.
Thao tác lỗi hoặc Ctrl-C không commit tài khoản mới. OAuth vẫn do provider thực hiện;
không gửi token, API key hoặc file auth cho AIS qua chat/command line.

`ais ls` hiển thị tài khoản theo provider và tóm tắt số AI đã nhận diện;
`ais doctor` liệt kê chi tiết các CLI AI đã biết trên `PATH` và app AI đã biết
trong `/Applications` hoặc `~/Applications`. Danh sách quét có cả AI chưa có adapter;
việc tìm thấy không có nghĩa AIS có thể chuyển tài khoản cho AI đó. Với launcher
`agy2`, `agy3`, ... có mẫu file-token đã kiểm chứng, AIS đánh dấu `existing account`.
Nếu thư mục `~/.gemini/antigravity-cli-N` còn quyền truy cập nhóm/người khác,
đặt `chmod 700` cho chính thư mục đó trước khi liên kết. `agy7` chưa có token
không được liên kết. Quét không đọc giá trị credential và không dò shell alias,
function hoặc ứng dụng ở vị trí tùy ý ngoài các đường dẫn trên.

## Cách hoạt động và giới hạn

- `~/.ais/state.json` chỉ chứa tên provider, tên profile, ID thư mục và lựa chọn.
  `AIS_HOME` có thể đổi vị trí này, phải là đường dẫn tuyệt đối và riêng tư.
- Credential do CLI chính thức lưu trong `~/.ais/profiles/<id>` hoặc Keychain riêng
  theo thư mục. Thư mục 0700, file AIS 0600 trên macOS/Linux; không có log token của AIS.
- Shim tìm CLI thật phía sau AIS trên PATH và `exec` nó. Không giữ thêm tiến trình
  AIS khi chạy CLI trên macOS/Linux. Native stdout/stderr được truyền nguyên vẹn;
  chính sách logging của CLI gốc vẫn thuộc provider.
- Chuyển tài khoản áp dụng cho **lần khởi chạy tiếp theo**, trên mọi terminal dùng
  cùng `AIS_HOME`. Phiên đang chạy và CLI con kế thừa root của phiên đó giữ nguyên tài khoản.
  Trong shell kế thừa một managed root, unset `CODEX_HOME`/`CLAUDE_CONFIG_DIR`/`AIS_AGY_PROFILE_ROOT`
  để dùng lựa chọn global mới. Muốn hai phiên khác
  nhau: chọn `work`, mở CLI ở terminal A; chọn `personal`, mở CLI ở terminal B.
- Đăng nhập lại tạo root mới; root cũ được giữ để phiên cũ vẫn refresh. AIS không
  sao chép token từ root cũ. Provider có thể thu hồi đăng nhập cũ ở phía máy chủ.
- `rm` là gỡ đăng ký, **không xóa credential ngay**. Việc giữ root có chủ đích để
  không xóa dữ liệu phiên đang hoạt động. `doctor` đếm root được giữ lại.
- Profile liên kết `agyN` chỉ chứa tên thư mục native trong metadata private.
  Token vẫn ở `~/.gemini/antigravity-cli-N`; `ais rm agy agyN`, gỡ AIS hoặc xóa
  root AIS không xóa token này. `ais login agy agyN` tạo root OAuth AIS mới và
  ngừng trỏ tới launcher cũ; launcher cũ tiếp tục dùng tài khoản của nó.
- Codex/Claude chụp settings, MCP, skills, hooks, plugins; Antigravity dùng
  cấu hình `~/.gemini` chung và chụp `settings.json`, `keybindings.json` riêng
  sau khi lọc auth.
  Đăng nhập lại lấy snapshot từ profile cũ. Cấu hình gốc không bị ghi đè.
  Đây là snapshot riêng, không tự đồng bộ thay đổi giữa các profile. Copy tối đa
  128 MiB, từ chối vòng symlink/special file. Executable hooks giữ quyền chạy.
- Lịch sử và credential MCP OAuth không được nhân bản. MCP definitions vẫn có,
  nhưng dịch vụ MCP có thể cần đăng nhập riêng. Profile mới có lịch sử riêng;
  chọn `default` để về lịch sử/cấu hình gốc. File cấu hình ngoài allowlist xem
  `core/provider.go`; cấu hình tuỳ biến ngoài danh sách cần thêm thủ công.
- AIS chọn **vùng đăng nhập native**, không ép model/provider/billing. Codex custom
  model providers, các flag auth/config bạn truyền trực tiếp, managed policies và
  hành vi `/login`/`logout` của native CLI vẫn có nghĩa nguyên bản. Để chuyển thuê
  bao OAuth, dùng cấu hình first-party không có credential override. AIS từ chối
  một số biến auth xung đột và cờ chuyển thư mục Antigravity và Claude `apiKeyHelper`/`settings.env` đã biết; đây
  không phải sandbox chống cấu hình hoặc hook tuỳ ý.
- Dùng `codex login/logout` hoặc `/login` ngay trong CLI vẫn sửa tài khoản của root
  phiên đó theo hành vi gốc. Muốn tái xác thực mà không đụng root đang chạy, dùng
  **`ais login`**. Absolute path tới CLI gốc hoặc `command` từ công cụ khác có thể
  bỏ qua PATH integration; AIS không can thiệp desktop app/IDE.
- Windows có build thử nghiệm. Chưa chứng nhận ACL, console, signals hoặc E2E.
  macOS Intel đã chạy E2E qua Rosetta trên ARM64 (chưa có máy Intel vật lý);
  Linux/Windows chỉ cross-build. macOS ARM64 đã chạy native E2E.

## Gỡ cài đặt và dọn credential

Trở về tài khoản gốc ngay:

**macOS / Linux:**
```sh
ais codex default
ais claude default
ais agy default
sh scripts/uninstall.sh
```

**Windows (PowerShell):**
```powershell
ais codex default
ais claude default
powershell -ExecutionPolicy Bypass -File scripts\uninstall.ps1
```
*(Nếu cài thủ công không dùng `uninstall.ps1`, hãy xóa `%LOCALAPPDATA%\ais\bin` khỏi User `PATH` và xóa thư mục `%LOCALAPPDATA%\ais`.)*

Uninstaller tự xóa cấu hình PATH của AIS; mở terminal mới sau khi gỡ.
Executable và cấu hình native gốc chưa từng bị thay thế nên không cần phục hồi bản
backup. Uninstaller giữ `~/.ais` (`%USERPROFILE%\.ais` trên Windows) để tránh làm hỏng phiên đang chạy.

Để xóa hẳn dữ liệu, **đóng mọi phiên native/AIS trước**, đăng xuất bằng CLI chính
thức ở từng root rồi mới xóa root đó. Mỗi root có `.ais-profile.json` ghi provider.
Ví dụ, thay `<id>` bằng ID thật trong `~/.ais/profiles` (`%USERPROFILE%\.ais\profiles` trên Windows):

```sh
# Chạy sau khi gỡ PATH integration hoặc dùng đường dẫn tuyệt đối tới CLI thật.
CODEX_HOME="$HOME/.ais/profiles/<id>" codex logout
CLAUDE_CONFIG_DIR="$HOME/.ais/profiles/<id>" claude auth logout
```

*(Trên PowerShell Windows, đặt `$env:CODEX_HOME = "$env:USERPROFILE\.ais\profiles\<id>"` hoặc `$env:CLAUDE_CONFIG_DIR = "$env:USERPROFILE\.ais\profiles\<id>"` trước khi chạy `codex logout` / `claude auth logout`.)*

Chỉ chạy lệnh tương ứng provider của root. Với Antigravity managed tạo mới, token nằm
trong file của root AIS: sau khi đóng mọi phiên, xóa root đó để bỏ credential local.
Với `agyN` liên kết, token ở thư mục `~/.gemini/antigravity-cli-N` của launcher gốc;
quản lý hoặc xóa nó riêng sau khi đóng mọi phiên native, nếu thực sự muốn thu hồi.
Không dùng `/logout` trên profile này để tránh tác động đến Keychain mặc định khi
chưa có xác nhận về phạm vi của lệnh logout trong chế độ file. Codex/Claude cần
native logout để dọn Keychain tương ứng. Sau khi xử lý mọi root và mọi phiên đã
đóng, có thể xóa `~/.ais` (hoặc `AIS_HOME` đã chọn). Không có
bước tự động xóa toàn bộ thư mục để tránh vô tình hủy phiên/credential còn dùng.

## Kiểm thử và build local

```sh
make test                  # Unit/race + subprocess E2E bằng fixture
make vet
make desktop-test          # Kiểm tra desktop Go + TypeScript
make coverage              # Gộp coverage unit + subprocess từ build mới
make release               # macOS arm64/amd64, Linux arm64/amd64, Windows amd64/arm64
make package-check         # Tạo gói macOS Universal, giải nén và thử cài/gỡ offline
# Lint tuỳ chọn, không nằm trong dependency của sản phẩm:
GOBIN="$PWD/.tools" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.7.2
make lint
```

`dist/SHA256SUMS` chứa checksum binary; `dist/PACKAGE_SHA256SUMS` chứa checksum
gói macOS. Không có CI/cloud upload hoặc API suy luận trong
các test. Fixture OAuth là dữ liệu giả và **không** chứng minh OAuth/refresh thật.
Xem [thiết kế](docs/DESIGN.md), [nghiên cứu](docs/RESEARCH.md),
[bảo mật](docs/SECURITY.md) và [nghiệm thu](docs/ACCEPTANCE.md).

## Đóng góp & Giấy phép

Đóng góp từ cộng đồng luôn được hoan nghênh! Vui lòng xem [CONTRIBUTING.md](CONTRIBUTING.md) và [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).
Dự án được phát hành theo giấy phép [MIT License](LICENSE).
