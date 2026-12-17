# W-Latch 설치

[Ubuntu](#ubuntu) · [Rocky Linux](#rocky-linux) · [macOS](#macos) · [소스 빌드](#소스-빌드) · [휴대용 Linux 패키지](#휴대용-linux-패키지)

GitHub **Releases**에서 설치 파일과 같은 버전의 `SHA256SUMS`를 받아 한 폴더에 저장하세요. 해당 폴더에서 설치 명령을 실행합니다. 체크섬이 맞지 않으면 두 파일의 버전을 확인하세요.

## Ubuntu

Ubuntu Server 24.04 LTS에서는 `dpkg --print-architecture`로 CPU 종류를 확인한 뒤 해당 `.deb` 파일을 받으세요.

```sh
tag=v1.2.3  # 받은 릴리스 태그로 변경
asset="passkey-gate-$tag-ubuntu-$(dpkg --print-architecture).deb"
entry=$(awk -v f="$asset" '$2 == f {print; found++} END {exit found != 1}' SHA256SUMS) &&
  printf '%s\n' "$entry" | sha256sum -c - &&
  sudo apt-get update &&
  sudo apt-get install "./$asset"
```

설치 후 [도메인 설정](../README.md#2-도메인-설정)으로 돌아가세요.

## Rocky Linux

Rocky Linux 8, 9, 10에서는 `uname -m`이 `x86_64`이면 `amd64.rpm`, `aarch64`이면 `arm64.rpm`으로 끝나는 파일을 받으세요.

```sh
tag=v1.2.3  # 받은 릴리스 태그로 변경
arch=$(uname -m)
case "$arch" in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; esac
asset="passkey-gate-$tag-rocky-$arch.rpm"
entry=$(awk -v f="$asset" '$2 == f {print; found++} END {exit found != 1}' SHA256SUMS) &&
  printf '%s\n' "$entry" | sha256sum -c - &&
  sudo dnf install "./$asset"
```

`firewalld`를 사용한다면 웹 서버에 필요한 HTTP·HTTPS 포트만 허용하세요. [도메인 설정](../README.md#2-도메인-설정) 후 Nginx를 연결할 때는 [SELinux 설정](proxy.md#nginx)도 확인하세요.

## macOS

**Releases**에서 설치 파일과 `SHA256SUMS`를 받으세요. Apple Silicon은 `macos-arm64.tar.gz`, Intel Mac은 `macos-amd64.tar.gz`로 끝나는 파일을 사용합니다. 아래 `v1.2.3`은 받은 릴리스 태그로 바꾸세요.

```sh
tag=v1.2.3
arch=$(uname -m)
if [ "$arch" = x86_64 ]; then arch=amd64; fi
asset="passkey-gate-$tag-macos-$arch.tar.gz"
(
  set -e
  entry=$(awk -v f="$asset" '$2 == f {print; found++} END {exit found != 1}' SHA256SUMS)
  printf '%s\n' "$entry" | shasum -a 256 -c -
  tar -xzf "$asset"
  cd "${asset%.tar.gz}"
  mkdir -p "$HOME/.local/bin"
  install -m 0755 passkey-gate "$HOME/.local/bin/passkey-gate"
  state="$HOME/Library/Application Support/W-Latch"
  install -d -m 0700 "$state"
  if [ ! -e "$state/config.yaml" ]; then install -m 0600 config.example.yaml "$state/config.yaml"; fi
)
```

`~/Library/Application Support/W-Latch/config.yaml`에 [도메인 설정](../README.md#2-도메인-설정)을 적용하세요. `db_path`에는 아래 명령으로 출력한 절대 경로를 입력합니다.

```sh
echo "$HOME/Library/Application Support/W-Latch/passkey-gate.db"
```

다음 명령으로 W-Latch를 실행하고 터미널을 열어 두세요.

```sh
"$HOME/.local/bin/passkey-gate" --config "$HOME/Library/Application Support/W-Latch/config.yaml" serve
```

다른 터미널에서 압축을 푼 폴더로 이동해 [웹 서버를 연결](proxy.md)한 뒤 첫 초대를 발급하세요.

```sh
"$HOME/.local/bin/passkey-gate" --config "$HOME/Library/Application Support/W-Latch/config.yaml" init --name '홍길동'
```

로컬에서 시험하려면 브라우저가 신뢰하는 인증서로 `https://localhost:8443`을 설정합니다. `rp_id`는 `localhost`, `origins`와 `registration_origin`은 `https://localhost:8443`을 사용하세요.

## 소스 빌드

Go 1.26 이상이 필요합니다. 저장소 루트에서 실행하세요. 웹 화면과 SQLite 드라이버는 실행 파일에 포함됩니다.

```sh
go build -trimpath -o passkey-gate ./cmd/passkey-gate
test -e passkey-gate.yaml || cp config.example.yaml passkey-gate.yaml
```

`passkey-gate.yaml`에 [도메인 설정](../README.md#2-도메인-설정)을 적용한 뒤 실행합니다.

```sh
./passkey-gate serve
```

다른 터미널에서 같은 저장소 루트로 이동해 [웹 서버를 연결](proxy.md)하고 첫 초대를 발급하세요. 기본 DB 경로가 상대 경로이므로 두 명령의 작업 폴더가 같아야 합니다.

```sh
./passkey-gate init --name '홍길동'
```

## 휴대용 Linux 패키지

직접 빌드한 `passkey-gate-linux-*.tar.gz`를 사용하는 경우에만 따르세요. SQLite CLI를 설치하고 압축을 푼 폴더에서 실행합니다.

```sh
getent group wlatch >/dev/null || sudo groupadd --system wlatch
id -u wlatch >/dev/null 2>&1 || sudo useradd --system --gid wlatch --no-create-home \
  --home-dir /var/lib/wlatch --shell /usr/sbin/nologin wlatch
sudo install -m 0755 passkey-gate /usr/local/bin/passkey-gate
sudo install -d -m 0750 -o root -g wlatch /etc/wlatch
if ! sudo test -e /etc/wlatch/config.yaml; then
  sudo install -m 0640 -o root -g wlatch config.example.yaml /etc/wlatch/config.yaml
  sudo sed -i 's|^db_path: .*|db_path: /var/lib/wlatch/passkey-gate.db|' /etc/wlatch/config.yaml
fi
sudo install -m 0644 deploy/systemd/* /etc/systemd/system/
sudo systemctl daemon-reload
```

[도메인 설정](../README.md#2-도메인-설정)부터 진행하세요. 명령에서 실행 파일은 `/usr/local/bin/passkey-gate`를, 웹 서버 설정은 압축을 푼 폴더의 `deploy/`를 사용하세요.

## 개발용 테스트

PR을 열거나 해당 브랜치에 새 커밋을 푸시하면 GitHub Actions의 **CI**가 Go 테스트와 패키지 빌드를 실행합니다. Ubuntu에서는 Caddy와 Nginx를 통한 패스키 로그인과 DB 백업을, Rocky Linux와 macOS에서는 패키지 실행을 확인합니다.

PR 없이 시험하려면 **Actions**에서 **CI**를 열고 **Run workflow**를 선택하세요. 두 방식 모두 릴리스를 게시하지 않습니다.

```sh
go test -race ./...
go vet ./...
```

브라우저 테스트에는 Node.js 20 이상과 테스트할 웹 서버가 필요합니다. Nginx 테스트는 `openssl`로 임시 인증서를 만듭니다.

```sh
cd tests/browser
npm ci
npx playwright-core install --with-deps chromium --only-shell
npm test             # Caddy
npm run test:nginx   # Nginx
```

`CADDY_BIN`, `NGINX_BIN`, `CHROMIUM_BIN`으로 실행 파일 경로를 지정할 수 있습니다. 설치한 Linux 패키지를 시험하려면 `WLATCH_TEST_BINARY=/usr/bin/passkey-gate`와 `WLATCH_TEST_DEPLOY=/usr/share/wlatch/deploy`를 환경 변수로 설정하세요.

테스트는 가상 인증기로 등록·로그인, 호스트별 세션, 쿠키 전달, 세션 폐기와 장애 시 차단을 확인합니다. 실제 기기의 생체 인증과 휴대폰 QR 연결은 배포한 도메인에서 확인하세요.
