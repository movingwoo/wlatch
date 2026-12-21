# W-Latch 운영

[설치 진단](#설치-진단) · [사용자 관리](#사용자-관리) · [패스키 복구](#패스키-복구) · [설정](#설정) · [백업과 복원](#백업과-복원) · [업그레이드](#업그레이드)

## 설치 진단

게이트와 웹 서버를 시작한 뒤 서비스 계정으로 실행하세요. macOS에서는 `"$HOME/.local/bin/wlatch" doctor`를 사용합니다.

```sh
sudo -u wlatch wlatch doctor
```

| 검사 | 실패 시 확인할 항목 |
|---|---|
| 설정 | 선택된 파일 경로, `rp_id`, `origins`, `registration_origin`과 환경 변수 |
| DB 권한 | DB 파일의 `0600` 권한, 서비스 계정의 읽기·쓰기 권한, WAL 파일을 만들 폴더의 쓰기 권한 |
| 게이트 | `listen`과 `path_prefix`로 구성한 내부 상태 확인 주소가 `200`을 반환하는지 |
| 프록시 | 각 허용 주소의 인증서, 로그인 페이지 `200`, 외부 인증 확인·상태 확인 경로 `404`, 루트 경로에서 HTML은 로그인으로 `302`, JSON은 `401`인지 |
| 백업 | `systemctl status wlatch-backup.timer`에서 타이머가 실행 중인지 |

프록시 검사는 설정된 도메인과 포트로 요청하되 연결은 `listen`의 루프백 IP로 보냅니다. 각 요청의 제한 시간은 3초이며, 출처별로 최대 10초 동안 검사합니다. 한 출처에서 시간이 초과돼도 다음 출처는 별도로 검사합니다.

공개 DNS나 외부 방화벽은 검사하지 않습니다. [개별 보호 경로](proxy.md#로그인-화면-확인)와 실제 기기 로그인은 별도로 확인하세요. 백업 검사는 타이머의 활성 상태만 확인합니다. [백업 파일 확인](#백업과-복원)은 따로 진행하세요.

진단은 DB를 생성하거나 권한을 바꾸지 않습니다. systemd가 없는 환경에서는 타이머 검사를 `SKIP`으로 표시합니다. 실패한 검사가 있으면 종료 코드는 `1`, 나머지는 `0`입니다.

## 사용자 관리

서버에서 W-Latch와 같은 계정, 설정 파일, DB를 사용하세요. Ubuntu와 Rocky Linux 패키지에서 새 사용자를 초대하는 예시입니다.

```sh
sudo -u wlatch wlatch invite --name '홍길동'
```

아래 명령 앞에 Linux 패키지에서는 `sudo -u wlatch wlatch`, macOS에서는 `"$HOME/.local/bin/wlatch"`, 소스 빌드에서는 `./wlatch --config ./wlatch.yaml`을 붙이세요. 숫자는 해당 목록에서 확인한 ID로 바꾸세요.

| 작업 | 명령 |
|---|---|
| 사용자 목록 | `users` |
| 첫 사용자 초대 | `init --name '홍길동'` |
| 새 사용자 초대 | `invite --name '홍길동' --ttl 24h` |
| 기존 사용자에게 패스키 추가 | `invite --user 1` |
| 만료·취소되지 않은 미사용 초대 목록 | `invites` |
| 초대 취소 | `invite revoke 3` 또는 `invite revoke --all` |
| 전체 또는 사용자별 패스키 목록 | `passkeys` 또는 `passkeys --user 1` |
| 패스키 별칭 변경 | `passkey rename 3 "회사 맥북"` |
| 패스키 삭제 | `passkey delete 3` |
| 계정 비활성화 또는 재활성화 | `user disable 1` 또는 `user enable 1` |
| 사용자별 또는 전체 세션 폐기 | `sessions revoke --user 1` 또는 `sessions revoke --all` |

초대 링크는 발급할 때 한 번만 출력됩니다. `#` 뒤의 값까지 포함한 전체 링크를 등록할 사용자에게만 전달하세요. 링크를 열면 브라우저가 주소 표시줄에서 이 값을 지웁니다. 등록 전에 새로고침했다면 처음 받은 링크를 다시 여세요.

`init`은 등록된 사용자가 없을 때만 실행할 수 있습니다. 첫 등록 전에 다시 실행하면 미사용 초대가 모두 취소됩니다. 이름을 생략하면 `Owner`로 등록됩니다. 첫 사용자에게 별도 관리 권한이 생기지는 않습니다.

패스키 별칭은 `passkeys`의 `LABEL` 열에 표시합니다. 지정하지 않은 별칭은 `-`로 표시합니다. 앞뒤 공백을 제외한 1~64자로 입력하세요. 줄바꿈과 탭 등 제어 문자는 사용할 수 없습니다. 별칭은 서버에서 패스키를 구분하는 용도이며 기기에 표시되는 이름이나 로그인 세션에는 영향을 주지 않습니다.

계정을 비활성화하거나 패스키를 하나라도 삭제하면 해당 사용자의 모든 세션이 폐기됩니다. 계정을 다시 활성화해도 이전 세션은 복구되지 않습니다. 사용하지 않은 초대는 별도로 취소하세요.

앱에 로그아웃 버튼을 추가하려면 같은 출처에서 폼이나 `fetch`로 `POST /_auth/logout`을 호출하세요. 성공하면 현재 세션을 종료하고 `204`를 반환합니다. 세션 폐기는 다음 요청부터 적용되며 이미 연결된 WebSocket이나 SSE는 끊지 않습니다.

## 패스키 복구

기기를 잃어버렸다면 서버에 SSH로 접속해 다음 순서로 처리합니다.

1. `users`로 사용자 ID를 확인하고 `passkeys --user <사용자 ID>`로 분실한 패스키의 ID를 찾습니다.
2. `passkey delete <패스키 ID>`로 해당 키를 삭제합니다. 사용자의 모든 세션도 폐기됩니다.
3. `invite --user <사용자 ID>`로 새 초대를 발급해 기존 계정에 패스키를 다시 등록합니다.

같은 패스키가 동기화된 기기에서도 재등록이 필요합니다. 목록의 `BE`는 동기화 가능 여부, `BS`는 마지막으로 확인한 백업 상태입니다.

## 설정

설정 파일은 아래 순서로 하나만 선택합니다. 지정한 파일이 없거나 선택한 파일을 읽을 수 없으면 오류를 반환합니다.

1. `wlatch --config FILE`로 지정한 파일
2. `WLATCH_CONFIG` 환경 변수로 지정한 파일
3. Linux의 `/etc/wlatch/config.yaml` 또는 macOS의 `~/Library/Application Support/W-Latch/config.yaml`
4. 현재 폴더의 `./wlatch.yaml`

상대 경로로 지정한 `db_path`와 `WLATCH_DB_PATH`는 실제 설정 파일이 있는 폴더를 기준으로 해석합니다. 심볼릭 링크를 사용하면 `wlatch doctor`에서 링크가 가리키는 설정 파일 경로를 확인할 수 있습니다. 설정 파일 없이 환경 변수만 쓰면 실행 폴더가 기준입니다.

새 DB는 `serve` 또는 `init`으로 초기화하세요. 조회나 사용자 관리 명령은 지정된 DB가 없으면 오류를 반환합니다. 기존 사용자 목록이 비어 있다면 `init`을 실행하기 전에 `doctor`가 표시하는 설정 파일과 DB 경로를 확인하세요.

`WLATCH_`로 시작하는 환경 변수는 [YAML 설정](../config.example.yaml)보다 우선합니다. 목록은 쉼표로 구분합니다. 아래 예시는 설정 파일 없이 실행하는 데 필요한 네 항목과 세션·요청 제한을 지정합니다.

```sh
export WLATCH_RP_ID=example.com
export WLATCH_RP_NAME=W-Latch
export WLATCH_ORIGINS=https://example.com,https://app.example.com
export WLATCH_REGISTRATION_ORIGIN=https://example.com
export WLATCH_SESSION_IDLE=12h
export WLATCH_RATELIMIT_BEGINS=10
```

여러 호스트에서 같은 패스키를 쓰려면 공통 도메인을 `rp_id`로 설정하고 각 HTTPS 주소를 `origins`에 추가하세요. 도메인은 소문자로 쓰고 경로, 끝의 `/`, 기본 포트 `:443`, 와일드카드는 생략합니다. 다른 포트는 `https://app.example.com:8443`처럼 명시하세요. `registration_origin`은 목록에 있는 주소와 정확히 일치해야 합니다. 로그인은 호스트마다 따로 합니다.

서버와 관리 명령에 같은 설정을 적용하세요. 셸에서 `export`한 값은 systemd 서비스에 자동으로 전달되지 않습니다. Linux 패키지의 설정 파일을 변경한 뒤에는 `sudo systemctl restart wlatch`로 적용하세요.

| 항목 | 기본값 |
|---|---|
| 세션 만료 | 마지막 활동 후 12시간 또는 로그인 후 7일 중 먼저 도달한 시점 |
| 초대 유효 시간 | 24시간 |
| 등록·로그인 요청 유효 시간 | 2분 |
| IP별 등록·로그인 시작 요청 | 합산 1분에 10회 |
| IP별 로그인 실패 | 10분 동안 5회 실패하면 15분간 로그인 차단 |
| IP별 유효하지 않은 초대 | 최근 1시간 동안 5회 이상이면 등록 시작 차단 |
| 요청 제한을 관리할 IP 수 | 10,000개 (`ratelimit.clients`) |

요청 제한을 초과하면 `429`를 반환합니다. 관리할 IP 수는 YAML의 `ratelimit.clients` 또는 환경 변수 `WLATCH_RATELIMIT_CLIENTS`에 양의 정수로 지정하세요.

마지막 활동 시각은 5분과 유휴 시간의 절반 중 더 짧은 간격으로 갱신합니다. 등록·로그인 요청과 IP별 제한은 메모리에 저장하며 만료 항목은 매분 정리합니다. 게이트를 재시작하면 진행 중이던 등록·로그인을 다시 시작해야 합니다.

## 백업과 복원

Linux 패키지는 `/usr/lib/systemd/system/`에 서비스와 백업 타이머를 설치합니다. 기본 DB는 `/var/lib/wlatch/wlatch.db`입니다. 상태 디렉터리 권한은 `0700`, DB 권한은 `0600`입니다.

- 타이머를 켜면 매일 `sqlite3`의 `.backup`으로 백업하고, 성공하면 `/var/lib/wlatch/backups/wlatch.db`를 교체합니다. 별도 저장소에도 사본을 보관하세요.
- DB 경로를 변경할 때는 백업 유닛의 `ExecStart`, `ReadOnlyPaths`, `ReadWritePaths`도 맞추세요. 원본은 읽기 전용으로 열지만 SQLite가 같은 폴더에 WAL 보조 파일을 만들 수 있어야 합니다.
- 서비스 로그는 `journalctl -u wlatch`에서 확인합니다. 키 삭제와 계정 비활성화는 `log_level`에 관계없이 기록됩니다. 관리 명령의 감사 로그도 보관하세요. Bash에서는 명령 끝에 `2> >(systemd-cat -t wlatch-cli)`를 붙이면 초대 링크와 별도로 표준 오류만 기록합니다.

새 백업을 만들려면 `sudo systemctl start wlatch-backup.service`를 실행하세요. **기존 백업에서 복원할 때는 이 명령을 실행하지 마세요.** 복원에 필요한 파일을 덮어쓸 수 있습니다. 백업 파일만 검사하려면 아래 2단계를 실행하세요.

### 복원 순서

아래는 Linux 패키지의 기본 경로를 사용합니다. **복원하면 현재 DB 내용이 교체됩니다.** 현재 데이터를 보존해야 한다면 복원할 파일과 다른 위치에 별도로 백업하세요. 단계가 실패하면 서비스를 중단한 상태에서 원인을 확인하세요.

1. 게이트와 백업을 중지하세요. 웹 서버는 계속 앱 접근을 차단해야 합니다. 새 서버에 복원한다면 먼저 `sudo install -d -m 0700 -o wlatch -g wlatch /var/lib/wlatch`로 DB 폴더를 준비하세요.

   ```sh
   sudo systemctl stop wlatch-backup.timer wlatch-backup.service wlatch.service
   ```

2. `backup`을 실제 백업 파일 경로로 바꾸세요. `wlatch` 계정으로 [SQLite의 `.restore`](https://sqlite.org/cli.html) 명령을 사용해 메모리에 복원합니다. 무결성 검사 결과가 `ok`, 스키마 버전이 `1`인지 확인하세요.

   ```sh
   backup=/var/lib/wlatch/backups/wlatch.db
   sudo -u wlatch sqlite3 :memory: ".restore '$backup'" 'PRAGMA integrity_check; PRAGMA user_version;'
   ```

3. `/etc/wlatch/config.yaml`의 `db_path`가 아래 복원 대상과 일치하는지 확인하세요. 같은 터미널에서 복원한 뒤 모든 세션과 미사용 초대를 폐기하세요.

   ```sh
   sudo -u wlatch test -s "$backup" &&
     sudo -u wlatch sqlite3 /var/lib/wlatch/wlatch.db ".restore '$backup'" &&
     sudo -u wlatch wlatch sessions revoke --all &&
     sudo -u wlatch wlatch invite revoke --all
   ```

4. [사용자와 패스키 목록](#사용자-관리)을 감사 로그와 대조하세요. 백업 이후의 `credential.deleted`와 `user.disabled`를 확인해 키 삭제와 계정 비활성화를 다시 적용하세요.
5. 서비스와 타이머를 시작하고 [설치 진단](#설치-진단)과 기존 패스키 로그인을 확인하세요.

   ```sh
   sudo systemctl enable --now wlatch.service wlatch-backup.timer
   sudo -u wlatch wlatch doctor
   ```

백업이 없어 새 DB로 시작한다면 `init`부터 다시 진행하고 모든 사용자가 패스키를 다시 등록해야 합니다.

## 업그레이드

### v0.1.0에서 전환

**Linux 패키지는 재설치가 필요합니다.** v0.2.0부터 패키지와 실행 파일, systemd 서비스의 이름이 `passkey-gate`에서 `wlatch`로 바뀌었습니다. 기존 설정과 DB는 자동으로 이전되지 않습니다.

| Linux 패키지 기본 경로 | v0.1.0 | v0.2.0 |
|---|---|---|
| 설정 파일 | `/etc/wlatch/config.yaml` | `/etc/wlatch/config.yaml` |
| DB | `/var/lib/wlatch/passkey-gate.db` | `/var/lib/wlatch/wlatch.db` |
| 백업 | `/var/lib/wlatch/backups/passkey-gate.db` | `/var/lib/wlatch/backups/wlatch.db` |

1. 설정 파일을 따로 보관하고 실제 DB 경로가 기존 백업 유닛과 일치하는지 확인하세요. 기존 서비스를 중지하고 마지막 백업을 만드세요.

   ```sh
   sudo systemctl disable --now passkey-gate-backup.timer passkey-gate.service &&
     sudo systemctl start passkey-gate-backup.service
   ```

2. [복원 순서](#복원-순서) 2단계에서 `backup=/var/lib/wlatch/backups/passkey-gate.db`로 기존 백업을 검사하고 별도 저장소에 복사하세요. 그다음 Ubuntu에서는 `sudo apt-get remove passkey-gate`, Rocky Linux에서는 `sudo dnf remove passkey-gate`로 이전 패키지를 제거하세요.
3. [새 패키지](install.md)를 설치하고 서비스 시작 전에 기존 `rp_id`와 허용 주소를 설정하세요. 이전 설정 파일이 남아 있을 수 있으므로 `db_path`를 새 백업 유닛이 사용하는 `/var/lib/wlatch/wlatch.db`로 맞추세요.
4. [복원 순서](#복원-순서)에 따라 기존 백업을 새 DB로 복원하세요. 2단계에서 v0.1.0 백업 경로를 사용하세요. 기존 사용자가 있으면 `init`은 실행되지 않습니다.

**macOS와 소스 빌드**에서는 기존 설정과 DB를 백업하고 이전 프로세스를 종료하세요. v0.1.0의 상대 DB 경로는 실행 폴더 기준이었습니다. 새 실행 파일을 시작하기 전에 기존 DB의 절대 경로를 `db_path`에 지정하고 `rp_id`를 유지하세요. 기존 `passkey-gate.yaml`을 계속 사용하려면 `wlatch --config /절대/경로/passkey-gate.yaml serve`처럼 파일을 직접 지정하세요.

### v0.2.0 이후

Ubuntu와 Rocky Linux에서는 새 패키지를 설치한 뒤 `sudo systemctl restart wlatch`를 실행합니다. 업그레이드 후에는 다시 로그인해야 할 수 있습니다. 휴대용 Linux 패키지에서 전환할 때는 `systemctl cat wlatch`로 기존 유닛과 로컬 변경 사항을 먼저 확인하세요.
