# W-Latch 운영

[사용자 관리](#사용자-관리) · [패스키 복구](#패스키-복구) · [설정](#설정) · [백업과 복원](#백업과-복원) · [업그레이드](#업그레이드)

## 사용자 관리

서버에서 W-Latch와 같은 계정, 설정 파일, DB를 사용하세요. Ubuntu와 Rocky Linux 패키지에서 새 사용자를 초대하는 예시입니다.

```sh
sudo -u wlatch /usr/bin/passkey-gate --config /etc/wlatch/config.yaml invite --name '홍길동'
```

다른 작업은 위 명령의 `invite`부터 끝까지를 아래 명령으로 바꿔 실행하세요. 숫자는 실제 사용자, 초대 또는 패스키 ID로 바꾸세요.

| 작업 | 명령 |
|---|---|
| 사용자 목록 | `users` |
| 새 사용자 초대 | `invite --name '홍길동' --ttl 24h` |
| 기존 사용자에게 패스키 추가 | `invite --user 1` |
| 초대 목록 | `invites` |
| 초대 취소 | `invite revoke 3` 또는 `invite revoke --all` |
| 사용자별 패스키 목록 | `passkeys --user 1` |
| 계정 비활성화 또는 재활성화 | `user disable 1` 또는 `user enable 1` |
| 사용자별 또는 전체 세션 폐기 | `sessions revoke --user 1` 또는 `sessions revoke --all` |

초대 링크는 발급할 때 한 번만 출력됩니다. 등록할 사용자에게만 전달하세요. 첫 등록 전에 `init`을 다시 실행하면 사용하지 않은 초대가 모두 취소됩니다. `init`에서 이름을 생략하면 `Owner`로 등록됩니다.

앱에 로그아웃 버튼을 추가하려면 같은 출처에서 폼이나 `fetch`로 `POST /_auth/logout`을 호출하세요.

## 패스키 복구

기기를 잃어버렸다면 서버에 SSH로 접속해 다음 순서로 처리합니다.

1. `users`로 사용자 ID를 확인하고 `passkeys --user <사용자 ID>`로 분실한 패스키의 ID를 찾습니다.
2. `passkey delete <패스키 ID>`로 해당 키를 삭제합니다. 사용자의 모든 세션도 폐기됩니다.
3. `invite --user <사용자 ID>`로 새 초대를 발급해 기존 계정에 패스키를 다시 등록합니다.

같은 패스키가 동기화된 기기에서도 재등록이 필요합니다. 목록의 `BE`는 동기화 가능 여부, `BS`는 마지막으로 확인한 백업 상태입니다.

## 설정

기본 파일은 `./passkey-gate.yaml`입니다. 다른 파일은 `--config` 또는 `WLATCH_CONFIG`로 지정합니다. 상대 `db_path`는 명령을 실행한 폴더 기준이므로 서버와 관리 명령에는 같은 절대 경로를 권장합니다.

[설정 예시](../config.example.yaml)의 값은 `WLATCH_`로 시작하는 환경 변수로 덮어쓸 수 있습니다. 목록은 쉼표로 구분합니다. 설정 파일 없이 환경 변수만 사용해도 됩니다.

```sh
export WLATCH_ORIGINS=https://example.com,https://app.example.com
export WLATCH_SESSION_IDLE=12h
export WLATCH_RATELIMIT_BEGINS=10
```

여러 호스트에서 같은 패스키를 쓰려면 공통 도메인을 `rp_id`로 설정하고 각 HTTPS 주소를 `origins`에 추가하세요. `registration_origin`은 그중 초대 링크를 열 주소입니다. 로그인은 호스트마다 한 번씩 합니다.

| 항목 | 기본값 |
|---|---|
| 세션 만료 | 마지막 활동 후 12시간 또는 로그인 후 7일 중 먼저 도달한 시점 |
| 초대 유효 시간 | 24시간 |
| 등록·로그인 요청 유효 시간 | 2분 |
| 요청 제한을 관리할 IP 수 | 10,000개 (`ratelimit.clients`) |

마지막 활동 시각은 5분과 유휴 시간의 절반 중 더 짧은 간격으로 갱신합니다. 등록·로그인 요청과 IP별 제한은 메모리에 저장하며 만료 항목은 매분 정리합니다. 게이트를 재시작하면 진행 중이던 등록·로그인을 다시 시작해야 합니다.

## 백업과 복원

Linux 패키지는 `/usr/lib/systemd/system/`에 서비스와 백업 타이머를 설치합니다. 기본 DB는 `/var/lib/wlatch/passkey-gate.db`입니다. 상태 디렉터리 권한은 `0700`, DB 권한은 `0600`입니다.

- 타이머를 켜면 매일 `sqlite3`의 `.backup`으로 백업하고, 성공하면 `/var/lib/wlatch/backups/passkey-gate.db`를 교체합니다. 별도 저장소에도 사본을 보관하세요.
- DB 경로를 변경할 때는 백업 유닛의 `ExecStart`, `ReadOnlyPaths`, `ReadWritePaths`도 맞추세요. 원본은 읽기 전용으로 열지만 SQLite가 같은 폴더에 WAL 보조 파일을 만들 수 있어야 합니다.
- 서비스 로그는 `journalctl -u passkey-gate`에서 확인합니다. 키 삭제와 계정 비활성화는 `log_level`에 관계없이 기록됩니다. 관리 명령의 감사 로그도 보관하세요. Bash에서는 명령 끝에 `2> >(systemd-cat -t passkey-gate-cli)`를 붙이면 초대 링크와 별도로 표준 오류만 기록합니다.

### 복원 순서

1. 게이트 서비스와 백업 타이머·서비스를 중단하세요. 복원 중에도 웹 서버가 앱 접근을 차단해야 합니다.
2. `wlatch` 계정으로 SQLite `.restore`를 실행해 DB를 복원하세요.
3. 복원된 DB를 지정해 `sessions revoke --all`과 `invite revoke --all`을 실행하세요.
4. 감사 로그에서 백업 이후의 `credential.deleted`와 `user.disabled`를 확인해 키 삭제와 계정 비활성화를 다시 적용하세요.
5. 게이트 서비스와 백업 타이머를 시작하세요.

백업이 없어 새 DB로 시작한다면 `init`부터 다시 진행하고 모든 사용자가 패스키를 다시 등록해야 합니다.

## 업그레이드

Ubuntu와 Rocky Linux에서는 새 패키지를 설치한 뒤 `sudo systemctl restart passkey-gate`를 실행합니다. 업그레이드 후에는 다시 로그인해야 할 수 있습니다. 휴대용 Linux 패키지에서 전환할 때는 `systemctl cat passkey-gate`로 기존 유닛과 로컬 변경 사항을 먼저 확인하세요.
