# W-Latch 설치

[Ubuntu](#ubuntu) · [Rocky Linux](#rocky-linux) · [macOS](#macos) · [소스 빌드](#소스-빌드) · [휴대용 Linux 패키지](#휴대용-linux-패키지)

v0.1.0(`passkey-gate`)을 사용 중이면 설치 전에 [기존 설정과 DB를 백업](operations.md#업그레이드)하세요.

[GitHub Releases](https://github.com/movingwoo/wlatch/releases)에서 설치 파일과 같은 버전의 `SHA256SUMS`를 한 폴더에 받으세요. 해당 폴더에서 아래 명령의 `v0.2.0`을 **받은 릴리스 태그로 변경**한 뒤 실행하세요. 파일명이 목록에 없거나 체크섬이 맞지 않으면 설치를 중단하고 버전과 CPU 종류를 확인하세요.

Ubuntu와 Rocky Linux 설치 파일은 이름에 모두 `linux`가 들어갑니다. 두 배포판 모두 `amd64`와 `arm64`를 지원합니다.

## Ubuntu

Ubuntu Server 24.04 LTS에서는 `dpkg --print-architecture`로 CPU 종류를 확인한 뒤 해당 `.deb` 파일을 받으세요.

```sh
tag=v0.2.0
asset="wlatch-$tag-linux-$(dpkg --print-architecture).deb"
entry=$(awk -v f="$asset" '$2 == f {print; found++} END {exit found != 1}' SHA256SUMS) &&
  printf '%s\n' "$entry" | sha256sum -c - &&
  sudo apt-get update &&
  sudo apt-get install "./$asset" &&
  wlatch version
```

출력된 버전이 받은 태그와 같으면 [도메인 설정](../README.md#2-도메인-설정)으로 돌아가세요.

## Rocky Linux

Rocky Linux 8, 9, 10에서는 `uname -m`이 `x86_64`이면 `amd64.rpm`, `aarch64`이면 `arm64.rpm`으로 끝나는 파일을 받으세요.

```sh
tag=v0.2.0
arch=$(uname -m)
case "$arch" in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; esac
asset="wlatch-$tag-linux-$arch.rpm"
entry=$(awk -v f="$asset" '$2 == f {print; found++} END {exit found != 1}' SHA256SUMS) &&
  printf '%s\n' "$entry" | sha256sum -c - &&
  sudo dnf install "./$asset" &&
  wlatch version
```

출력된 버전이 받은 태그와 같은지 확인하세요. `firewalld`를 사용한다면 웹 서버에 필요한 HTTP·HTTPS 포트만 허용하세요. [도메인 설정](../README.md#2-도메인-설정) 후 Nginx를 연결할 때는 [SELinux 설정](proxy.md#nginx)도 확인하세요.

## macOS

Apple Silicon은 `macos-arm64.tar.gz`, Intel Mac은 `macos-amd64.tar.gz`로 끝나는 파일을 사용합니다.

```sh
tag=v0.2.0
arch=$(uname -m)
if [ "$arch" = x86_64 ]; then arch=amd64; fi
asset="wlatch-$tag-macos-$arch.tar.gz"
(
  set -e
  entry=$(awk -v f="$asset" '$2 == f {print; found++} END {exit found != 1}' SHA256SUMS)
  printf '%s\n' "$entry" | shasum -a 256 -c -
  tar -xzf "$asset"
  cd "${asset%.tar.gz}"
  mkdir -p "$HOME/.local/bin"
  install -m 0755 wlatch "$HOME/.local/bin/wlatch"
  state="$HOME/Library/Application Support/W-Latch"
  install -d -m 0700 "$state"
  if [ ! -e "$state/config.yaml" ]; then install -m 0600 config.example.yaml "$state/config.yaml"; fi
  "$HOME/.local/bin/wlatch" version
)
```

출력된 버전이 받은 태그와 같은지 확인하고 `~/Library/Application Support/W-Latch/config.yaml`에 [도메인 설정](../README.md#2-도메인-설정)을 적용하세요. W-Latch는 이 파일을 자동으로 찾습니다. 기본 설정에서는 같은 폴더에 `wlatch.db`를 만듭니다.

로컬에서 시험하려면 `rp_id`는 `localhost`, `origins`와 `registration_origin`은 `https://localhost:8443`으로 설정하세요. 웹 서버에서는 브라우저와 `doctor`가 모두 신뢰하는 인증서를 사용하세요.

다음 명령으로 W-Latch를 실행하고 터미널을 열어 두세요.

```sh
"$HOME/.local/bin/wlatch" serve
```

다른 터미널에서 압축을 푼 폴더로 이동해 [웹 서버를 연결](proxy.md)하세요. 새로 설치했다면 진단을 거쳐 [첫 초대](../README.md#5-첫-사용자-등록)를 발급하세요.

```sh
"$HOME/.local/bin/wlatch" doctor &&
  "$HOME/.local/bin/wlatch" init --name '홍길동'
```

## 소스 빌드

Go 1.26 이상이 필요합니다. 저장소 루트에서 실행하세요. 웹 화면과 SQLite 드라이버는 실행 파일에 포함됩니다.

```sh
go build -trimpath -o wlatch ./cmd/wlatch
test -e wlatch.yaml || cp config.example.yaml wlatch.yaml
```

`wlatch.yaml`에 [도메인 설정](../README.md#2-도메인-설정)을 적용한 뒤 실행합니다. 설치본과 함께 쓸 때는 [자동 탐색 순서](operations.md#설정)에 따라 설치본 설정을 먼저 읽으므로 아래처럼 파일을 명시하세요.

```sh
./wlatch --config ./wlatch.yaml serve
```

다른 터미널에서 저장소 루트로 이동해 [웹 서버를 연결](proxy.md)하고 [설치 진단](operations.md#설치-진단)을 실행하세요. systemd가 실행 중인 Linux에서 백업 타이머를 설치하지 않았다면 타이머 검사가 실패합니다.

```sh
./wlatch --config ./wlatch.yaml doctor
```

처음 설치했다면 첫 사용자를 초대하세요. 다른 폴더에서 관리 명령을 실행할 때도 같은 설정 파일을 지정하세요.

```sh
./wlatch --config ./wlatch.yaml init --name '홍길동'
```

## 휴대용 Linux 패키지

직접 빌드한 `wlatch-linux-*.tar.gz`를 사용하는 경우에만 따르세요. 빌드 호스트에 Go와 `bsdtar`를 준비하고 저장소 루트에서 `./scripts/build-linux.sh`를 실행하면 `dist/`에 두 아키텍처의 압축 파일과 `SHA256SUMS`가 생성됩니다.

설치할 서버에 SQLite CLI를 설치하고 CPU에 맞는 압축 파일을 푼 폴더에서 실행하세요.

```sh
getent group wlatch >/dev/null || sudo groupadd --system wlatch
id -u wlatch >/dev/null 2>&1 || sudo useradd --system --gid wlatch --no-create-home \
  --home-dir /var/lib/wlatch --shell /usr/sbin/nologin wlatch
sudo install -m 0755 wlatch /usr/local/bin/wlatch
sudo install -d -m 0750 -o root -g wlatch /etc/wlatch
if ! sudo test -e /etc/wlatch/config.yaml; then
  sudo install -m 0640 -o root -g wlatch config.example.yaml /etc/wlatch/config.yaml
  sudo sed -i 's|^db_path: .*|db_path: /var/lib/wlatch/wlatch.db|' /etc/wlatch/config.yaml
fi
sudo install -m 0644 deploy/systemd/* /etc/systemd/system/
sudo systemctl daemon-reload
```

[도메인 설정](../README.md#2-도메인-설정)부터 진행하세요. 명령에서 실행 파일은 `/usr/local/bin/wlatch`를, 웹 서버 설정은 압축을 푼 폴더의 `deploy/`를 사용하세요.

## 개발용 테스트

PR을 열거나 해당 브랜치에 새 커밋을 푸시하면 GitHub Actions의 **CI**가 Go 테스트와 패키지 빌드를 실행합니다. Ubuntu에서는 Caddy와 Nginx를 통한 패스키 로그인과 DB 백업·복원을, Rocky Linux와 macOS에서는 패키지 실행을 확인합니다.

PR 없이 시험하려면 **Actions**에서 **CI**를 열고 **Run workflow**를 선택하세요. 두 방식 모두 릴리스를 게시하지 않습니다. CI와 릴리스 빌드는 저장소의 `.go-version`에 지정된 Go 버전을 사용합니다.

```sh
go test -race ./...
go vet ./...
go build ./...
```

브라우저 테스트에는 Node.js 20 이상과 테스트할 웹 서버가 필요합니다. Nginx 테스트는 `openssl`로 임시 인증서를 만듭니다. 저장소 루트에서 다음 명령으로 Chromium을 준비하세요.

```sh
cd tests/browser
npm ci
npx playwright-core install --with-deps chromium --only-shell
```

같은 폴더에서 Caddy는 `npm test`, Nginx는 `npm run test:nginx`로 시험하세요.

`CADDY_BIN`, `NGINX_BIN`, `CHROMIUM_BIN`으로 실행 파일 경로를 지정할 수 있습니다. 설치한 Linux 패키지를 시험하려면 `WLATCH_TEST_BINARY=/usr/bin/wlatch`와 `WLATCH_TEST_DEPLOY=/usr/share/wlatch/deploy`를 환경 변수로 설정하세요.

테스트는 가상 인증기로 등록·로그인, 호스트별 세션, 쿠키 전달, 세션 폐기와 장애 시 차단을 확인합니다. 실제 기기의 생체 인증과 휴대폰 QR 연결은 배포한 도메인에서 확인하세요.
