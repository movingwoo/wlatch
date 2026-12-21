# W-Latch

W-Latch는 패스키 게이트입니다. 
Caddy나 Nginx 웹서버 뒤에서 운영 중인 서비스에 패스키 로그인을 추가합니다.

**초대 링크를 받은 경우** 링크를 열고 **패스키 등록하기**를 선택합니다.  
기기에서 등록을 마친 뒤 **패스키로 로그인**을 선택하여 패스키로 로그인합니다.  

## 1. 서버에 설치

**Releases**에서 CPU에 맞는 Linux 설치 파일과 `SHA256SUMS`를 받습니다.
[Ubuntu 24.04](docs/install.md#ubuntu)는 `.deb`, [Rocky Linux 8–10](docs/install.md#rocky-linux)은 `.rpm`을 선택합니다.

v0.1.0을 사용 중이라면 먼저 [재설치 안내](docs/operations.md#업그레이드)를 확인하세요.

이하 명령은 Linux 기준입니다.  
[macOS 설치](docs/install.md#macos)와 [소스 빌드](docs/install.md#소스-빌드)는 각 문서를 참조해주세요.

## 2. 도메인 설정

`/etc/wlatch/config.yaml` 설정 파일을 열고 아래 항목을 수정합니다.  
`example.com`은 실제 사용할 서비스 도메인으로 바꿉니다.

```yaml
rp_id: example.com
rp_name: W-Latch
origins:
  - https://example.com
registration_origin: https://example.com
```

`rp_id`에는 도메인만, `rp_name`에는 서비스 이름을 입력합니다.  
`origins`와 `registration_origin`에는 `https://`를 포함한 주소를 입력합니다.

## 3. W-Latch 실행

```sh
sudo systemctl enable --now wlatch.service wlatch-backup.timer
curl -fsS --retry 5 --retry-connrefused -o /dev/null -w '%{http_code}\n' http://127.0.0.1:9000/_auth/healthz
```

`200`이 나오면 다음 단계로 진행합니다.  

## 4. 웹 서버 연결

`127.0.0.1:8080`처럼 같은 서버에서만 접속할 수 있게 설정합니다.  
다음으로 [Caddy](docs/proxy.md#caddy) 또는 [Nginx](docs/proxy.md#nginx)에 W-Latch를 연결합니다.

[설치 진단](docs/operations.md#설치-진단)을 실행한 뒤 브라우저의 새 비공개 창에서 서비스 주소를 열어 **패스키 로그인** 화면을 확인합니다.

```sh
sudo -u wlatch wlatch doctor
```

## 5. 첫 사용자 등록

```sh
sudo -u wlatch wlatch init --name '홍길동'
```

본인 계정이라면 출력된 링크를 열어 패스키를 등록하고 로그인합니다.  
다른 사람을 초대한다면 링크를 해당 사용자에게 전송합니다.  
기본 유효 시간은 24시간이며 사용된 링크는 폐기됩니다.

두 번째 사용자부터는 `init` 대신 `invite`를 사용해 초대합니다.

[사용자 관리와 패스키 복구](docs/operations.md#사용자-관리) · [백업과 복원](docs/operations.md#백업과-복원) · [전체 설정 예시](config.example.yaml)

## 라이선스

[MIT 라이선스](LICENSE) · [외부 소프트웨어 라이선스 및 고지](THIRD_PARTY_NOTICES)
