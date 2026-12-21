# 웹 서버 연결

[Caddy](#caddy)와 [Nginx](#nginx) 중 사용 중인 웹 서버 하나만 설정하세요. 예시의 `example.com`과 `127.0.0.1:8080`은 실제 도메인과 앱 주소로 바꿉니다. W-Latch의 `origins`에 등록한 모든 주소에서 HTTPS로 접속할 수 있도록 설정하세요.

예시 설정은 사이트 전체를 보호하며 `/_auth/` 아래 경로는 W-Latch가 사용합니다. 세션이 없는 웹훅, 모니터링 요청, API 클라이언트도 차단되므로 적용 전에 호출 경로를 확인하세요. 로그인한 사용자의 경로별 접근 권한은 앱에서 관리합니다.

웹 서버와 W-Latch, 앱은 같은 서버에서 실행합니다. 게이트와 앱은 루프백에서만 접속할 수 있게 설정하세요. Docker에서 앱 포트를 게시할 때도 `127.0.0.1`에 바인딩하세요.

## Caddy

| OS | Caddy 설치 | Caddyfile |
|---|---|---|
| Ubuntu | Caddy 공식 stable APT 저장소 등록 후 `sudo apt-get update && sudo apt-get install caddy` | `/etc/caddy/Caddyfile` |
| Rocky Linux | `sudo dnf install dnf-plugins-core`, `sudo dnf copr enable @caddy/caddy`, `sudo dnf install caddy` 순서 | `/etc/caddy/Caddyfile` |
| macOS | `brew install caddy` | `$(brew --prefix)/etc/Caddyfile` |

[Caddy 설치 안내](https://caddyserver.com/docs/install) · [Homebrew Caddy](https://formulae.brew.sh/formula/caddy)

### 1. 설정 파일 복사

Ubuntu와 Rocky Linux 패키지는 먼저 `cd /usr/share/wlatch`를 실행하세요. 다른 환경에서는 `deploy/`가 있는 폴더에서 실행합니다.

Linux

```sh
sudo install -m 0644 deploy/caddy/latch.caddy /etc/caddy/latch.caddy
```

macOS

```sh
install -m 0644 deploy/caddy/latch.caddy "$(brew --prefix)/etc/latch.caddy"
```

### 2. 사이트에 인증 추가

`Caddyfile`의 전역 옵션 블록 바로 뒤에 `import latch.caddy`를 추가하세요. 전역 옵션이 없다면 첫 줄에 둡니다. 보호할 사이트 블록 안에는 `import latch`를 추가합니다.

```caddyfile
import latch.caddy

example.com {
	header Strict-Transport-Security "max-age=31536000"
	import latch
	reverse_proxy 127.0.0.1:8080
}
```

`handle`, `handle_path`, `invoke`, `rewrite` 또는 `try_files`가 있으면 인증 전에 경로가 바뀌거나 요청이 처리될 수 있습니다. 이때는 보호할 경로의 처리 지시어를 [`route` 블록](https://caddyserver.com/docs/caddyfile/directives/route)으로 감싸고 블록의 첫 줄에 `import latch`를 한 번만 넣으세요. [라우팅 예시](../deploy/caddy/Caddyfile) · [SPA 예시](../deploy/caddy/spa.Caddyfile)

### 3. 설정 검사와 적용

Linux에서 실행합니다.

```sh
sudo caddy validate --config /etc/caddy/Caddyfile &&
  sudo systemctl enable --now caddy &&
  sudo systemctl reload caddy
```

macOS에서는 `caddy validate --config "$(brew --prefix)/etc/Caddyfile" && brew services restart caddy`를 실행합니다.

[로그인 화면 확인](#로그인-화면-확인)으로 이동하세요.

## Nginx

| OS | Nginx 설치 | 가상 호스트 설정 |
|---|---|---|
| Ubuntu | `sudo apt-get install nginx` | `/etc/nginx/conf.d/wlatch-site.conf` |
| Rocky Linux | `sudo dnf install nginx` | `/etc/nginx/conf.d/wlatch-site.conf` |
| macOS | `brew install nginx` | `$(brew --prefix)/etc/nginx/servers/wlatch-site.conf` |

`nginx -V 2>&1` 출력에 [인증 모듈](https://nginx.org/en/docs/http/ngx_http_auth_request_module.html) 옵션 `--with-http_auth_request_module`이 있는지 확인하세요. Rocky Linux에서 SELinux가 Enforcing이면 [네트워크 연결 정책](https://docs.redhat.com/en/documentation/red_hat_enterprise_linux/9/html/deploying_web_servers_and_reverse_proxies/setting-up-and-configuring-nginx_deploying-web-servers-and-reverse-proxies)을 확인하고 필요할 때 `sudo setsebool -P httpd_can_network_connect on`을 적용합니다.

### 1. 공통 파일 복사

Ubuntu와 Rocky Linux 패키지는 먼저 `cd /usr/share/wlatch`를 실행하세요. 다른 환경에서는 `deploy/`가 있는 폴더에서 실행합니다.

Linux

```sh
sudo install -d /etc/nginx/wlatch
sudo install -m 0644 deploy/nginx/latch.conf deploy/nginx/error-pages.conf deploy/nginx/*-headers.conf /etc/nginx/wlatch/
```

macOS

```sh
conf="$(brew --prefix)/etc/nginx"
mkdir -p "$conf/wlatch" "$conf/servers"
install -m 0644 deploy/nginx/latch.conf deploy/nginx/error-pages.conf deploy/nginx/*-headers.conf "$conf/wlatch/"
```

### 2. 사이트에 인증 추가

**기존 사이트**는 HTTPS `server` 블록에 아래 두 줄을 넣으세요. 기존 HSTS 정책은 `wlatch/security-headers.conf`에 맞춰 한 곳에서 관리합니다. 아래의 **새 사이트** 복사 단계는 건너뛰세요.

```nginx
include wlatch/security-headers.conf;
include wlatch/latch.conf;
```

**새 사이트**는 [사이트 예시](../deploy/nginx/site.conf)를 위 표의 가상 호스트 경로에 복사합니다. 이미 두 설정을 포함합니다.

Linux

```sh
sudo install -m 0644 deploy/nginx/site.conf /etc/nginx/conf.d/wlatch-site.conf
```

macOS

```sh
install -m 0644 deploy/nginx/site.conf "$(brew --prefix)/etc/nginx/servers/wlatch-site.conf"
```

`server_name`, 인증서와 키 경로, 각 `proxy_pass` 주소를 수정하세요. 사용하지 않는 도메인이나 `/api/` 블록은 제거합니다. macOS에서 443을 사용할 수 없다면 `listen 8443 ssl;`로 바꾸고 W-Latch의 HTTPS 주소에도 `:8443`을 붙이세요. [Homebrew 기본 사이트](https://formulae.brew.sh/formula/nginx)와 앱이 8080을 동시에 쓰지 않도록 확인하세요.

### 3. 기존 경로 확인

- 보호할 앱의 `location`이 `server`의 `auth_request`를 상속하는지 확인하세요. `auth_request off`는 인증 검사를 끕니다. [`satisfy any`](https://nginx.org/en/docs/http/ngx_http_core_module.html#satisfy)를 쓰면 다른 접근 규칙만으로도 요청이 허용될 수 있습니다.
- `location`에 자체 `proxy_set_header`나 `error_page`가 있으면 해당 종류의 상위 설정을 상속하지 않습니다. 아래처럼 필요한 파일을 포함하고 `Host`, `Cookie`, `Auth-User`와 401·500 처리 규칙이 중복되지 않게 하세요. [헤더 상속](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_set_header) · [오류 페이지 상속](https://nginx.org/en/docs/http/ngx_http_core_module.html#error_page)
- `return`은 인증보다 먼저 실행됩니다. 보호할 콘텐츠는 정적 파일이나 앱에서 제공하세요.

```nginx
location /api/ {
    include wlatch/backend-headers.conf;
    proxy_set_header X-Request-ID $request_id;
    error_page 404 /errors/404.html;
    include wlatch/error-pages.conf;
    proxy_pass http://127.0.0.1:8081;
}
```

```nginx
location = /private/report.html {
    root /srv/www;
}
```

`backend-headers.conf`는 `proxy_pass`용입니다. FastCGI와 uWSGI는 기존 앱 설정에 [FastCGI 헤더](../deploy/nginx/fastcgi-headers.conf) 또는 [uWSGI 헤더](../deploy/nginx/uwsgi-headers.conf)를 포함하세요. 기존 매개변수와 겹치는 이름은 한 번만 선언합니다.

```nginx
location = /index.php {
    include fastcgi_params;
    fastcgi_param SCRIPT_FILENAME /srv/app/index.php;
    include wlatch/fastcgi-headers.conf;
    fastcgi_pass unix:/run/php/php-fpm.sock;
}
location /service/ {
    include uwsgi_params;
    include wlatch/uwsgi-headers.conf;
    uwsgi_pass unix:/run/uwsgi/app.sock;
}
```

### 4. 설정 검사와 적용

Linux에서 실행합니다.

```sh
sudo nginx -t &&
  sudo systemctl enable --now nginx &&
  sudo systemctl reload nginx
```

macOS에서는 `nginx -t && brew services restart nginx`를 실행합니다.

## 로그인 화면 확인

새 비공개 창에서 보호할 주소를 열어 **패스키 로그인** 화면이 나오는지 확인하세요. 앱이 바로 보이면 해당 경로의 웹 서버 설정을 먼저 확인합니다.

아래 `url`을 실제 보호할 주소로 바꿔 각 경로에서 확인하세요. 미인증 요청 중 `Accept`에 `text/html`이 있는 GET만 `302`를 받고 나머지는 `401`을 받습니다. 첫 응답의 `Location`에서 로그인 주소와 `rd`에 담긴 원래 경로를 확인하세요.

```sh
url=https://example.com/private/report.html
curl -sS -o /dev/null -D - -H 'Accept: text/html' "$url"
curl -sS -o /dev/null -D - -H 'Accept: application/json' "$url"
curl -sS -o /dev/null -D - -X POST -H 'Accept: text/html' "$url"
```

Nginx에서는 HTML GET에 대한 내부 인증 응답이 `401`입니다. `wlatch/error-pages.conf`가 지정한 오류 처리 경로에서 `Location`이 있으면 브라우저에 `302`를 보냅니다.

백엔드 로그에서 세 요청이 전달되지 않았는지 확인하세요. 외부에서 `/_auth/verify`와 `/_auth/healthz`를 호출하면 모두 `404`가 정상입니다. 게이트나 DB에 장애가 발생해도 요청이 앱에 전달되면 안 됩니다.

[첫 사용자 등록](../README.md#5-첫-사용자-등록) · [macOS](install.md#macos) · [소스 빌드](install.md#소스-빌드)

## 헤더와 쿠키

- `listen`은 숫자로 된 루프백 IP와 포트로 지정하세요. W-Latch는 `trusted_proxies`에 포함된 주소에서 온 `X-Forwarded-*` 헤더만 신뢰합니다. 기본값은 `127.0.0.1/32`입니다.
- 예시 설정은 클라이언트가 보낸 `Auth-User`를 검증된 사용자의 숫자 ID로 교체합니다. 게이트의 `__Host-wlatch-session`과 등록·로그인용 `__Host-wlatch-ceremony-…` 쿠키를 제거하고 앱 쿠키와 요청 본문은 전달합니다.
- `listen`, `path_prefix`, `user_header`를 바꾸면 웹 서버 설정도 맞추세요. `user_header: ""`를 사용한다면 Caddy의 `copy_headers`에서 `Auth-User`만 빼고 `X-WLatch-Backend-Cookie`는 유지하세요. 앱이 신뢰하는 인증 헤더에 클라이언트가 보낸 값이 그대로 전달되지 않도록 합니다.
