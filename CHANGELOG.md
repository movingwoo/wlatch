# 변경 내역

## 미출시

- W-Latch 라이선스를 MIT에서 GNU AGPL v3.0(`AGPL-3.0-only`)으로 변경했습니다. v0.1.0과 v0.2.0에는 기존 MIT 라이선스가 적용됩니다.

## 0.2.0 - 2026-12-21

**0.1.0에서 업그레이드할 때는 먼저 설정 파일과 DB를 백업하세요.**
Linux 패키지는 재설치가 필요하며 기존 데이터는 자동으로 이전되지 않습니다.
[기존 사용자와 패스키를 유지하는 방법](https://github.com/movingwoo/wlatch/blob/v0.2.0/docs/operations.md#업그레이드)

<details>
<summary>설치와 실행</summary>

- 실행 파일, Linux 패키지, systemd 서비스 이름을 `passkey-gate`에서 `wlatch`로 변경
- 기본 DB 파일 이름을 `passkey-gate.db`에서 `wlatch.db`로 변경
- Ubuntu와 Rocky Linux 설치 파일 이름에 `linux`를 공통으로 사용. Ubuntu는 `.deb`, Rocky Linux는 `.rpm`으로 구분

</details>

<details>
<summary>설치 진단</summary>

- `wlatch doctor`로 설정 파일, DB 권한, 게이트 상태, 웹 서버의 인증 처리와 systemd 백업 타이머를 한 번에 확인
- 여러 도메인을 설정한 경우 한 곳에서 응답이 늦어져도 나머지 도메인을 각각 검사

</details>

<details>
<summary>패스키 관리</summary>

- `wlatch passkey rename 3 "회사 맥북"`처럼 패스키에 별칭을 붙이고 `wlatch passkeys`의 `LABEL` 열에서 확인
- 별칭을 바꿔도 기기에 표시되는 이름과 로그인 상태는 그대로 유지

</details>

<details>
<summary>설정과 DB</summary>

- Linux와 macOS에서 설치한 설정 파일을 자동으로 찾고, 설치 경로에 파일이 없으면 현재 폴더의 `wlatch.yaml`을 읽도록 변경
- 상대 DB 경로의 기준을 실제 설정 파일이 있는 폴더로 변경. 다른 폴더에서 실행하거나 심볼릭 링크로 같은 설정 파일을 열어도 같은 DB 사용
- 사용자·초대·패스키 목록을 조회할 때 DB가 없으면 빈 DB를 만들던 문제 수정
- `WLATCH_RATELIMIT_CLIENTS`로 지정한 IP 수 제한이 적용되지 않던 문제 수정

</details>

## 0.1.0 - 2026-12-17

W-Latch의 첫 공개 릴리스입니다. Caddy나 Nginx 뒤에서 운영하는 웹 서비스에 패스키 로그인을 추가합니다.

<details>
<summary>패스키 등록과 로그인</summary>

- 관리자가 발급한 일회용 초대 링크로 패스키 등록
- 등록을 마친 뒤 기기의 PIN이나 생체 인증으로 본인을 확인하고 별도로 로그인
- 여러 하위 도메인에서 같은 패스키를 사용할 수 있고 로그인 세션은 호스트별로 관리

</details>

<details>
<summary>웹 서버 연동</summary>

- Caddy의 `forward_auth`와 Nginx의 `auth_request` 지원
- 로그인하면 처음 요청한 페이지로 복귀
- 앱에 사용자 ID와 앱 쿠키를 전달하고 게이트 쿠키는 제거

</details>

<details>
<summary>사용자 관리와 복구</summary>

- 서버에서 `passkey-gate` 명령으로 사용자 초대, 패스키 추가·삭제, 계정 비활성화와 세션 폐기 지원
- 패스키를 분실하면 기존 계정에 새 초대 링크를 발급해 다시 등록
- Linux에서 systemd 타이머로 매일 SQLite DB를 백업하는 기능 제공

</details>

<details>
<summary>설치 파일</summary>

- Ubuntu 24.04, Rocky Linux 8·9·10, macOS용 설치 파일을 amd64와 arm64로 제공
- 다운로드한 파일을 확인할 수 있도록 `SHA256SUMS` 제공

</details>
