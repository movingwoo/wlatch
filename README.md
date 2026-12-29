# W-Latch

W-Latch는 경량 패스키 게이트입니다.  
Caddy나 Nginx 뒤에서 운영하는 웹 서비스에 패스키 로그인을 추가합니다.  

## 1. 서버에 설치

[GitHub Releases](https://github.com/movingwoo/wlatch/releases)에서 운영체제에 맞는 릴리즈를 다운로드합니다.  

아래 명령은 Linux 패키지 기준입니다.  
[macOS 설치](docs/install.md#macos)와 [소스 빌드](docs/install.md#소스-빌드)는 각각 문서를 참조합니다.

## 2. 도메인 설정

`/etc/wlatch/config.yaml`에서 아래 항목들을 수정합니다.  

```yaml
rp_id: example.com
rp_name: W-Latch
origins:
  - https://example.com
registration_origin: https://example.com
```

`rp_id`에는 도메인 주소, `rp_name`에는 서비스 이름을 입력합니다.  
`origins`에는 마지막 `/` 없이 HTTPS 주소를 입력합니다.  
`registration_origin`은 초대 링크 도메인입니다.

## 3. W-Latch 실행

```sh
sudo systemctl enable --now wlatch.service wlatch-backup.timer
curl -fsS --retry 5 --retry-connrefused -o /dev/null -w '%{http_code}\n' http://127.0.0.1:9000/_auth/healthz
```

`200`이 나오면 다음 단계로 진행합니다.

## 4. 웹 서버 연결

[Caddy](docs/proxy.md#caddy) 또는 [Nginx](docs/proxy.md#nginx)에 W-Latch를 연결한 뒤 [설치 진단](docs/operations.md#설치-진단)을 실행합니다.

```sh
sudo -u wlatch wlatch doctor
```

진단이 통과하면 **패스키 로그인** 화면을 확인합니다.

## 5. 첫 사용자 등록

```sh
sudo -u wlatch wlatch init --name '홍길동'
```

등록할 사용자에게 링크를 전달합니다.  
링크는 기본 24시간 동안 유효하며 일회용입니다.  

첫 사용자가 등록한 뒤에는 [`invite`로 사용자를 추가](docs/operations.md#사용자-관리)합니다.

[패스키 복구](docs/operations.md#패스키-복구) · [백업과 복원](docs/operations.md#백업과-복원) · [전체 설정 예시](config.example.yaml)

## 라이선스

Copyright (c) 2026 W-Latch contributors

W-Latch는 [GNU Affero General Public License v3.0](LICENSE) (`AGPL-3.0-only`)에 따라 배포됩니다.

[외부 소프트웨어 라이선스 및 고지](THIRD_PARTY_NOTICES)
