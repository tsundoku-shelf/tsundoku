# Reverse proxy and HTTPS

Tsundoku itself speaks plain HTTP on port 8080. For anything beyond your home network, put a reverse proxy in front of it that terminates HTTPS (Caddy, nginx, Traefik and so on).

You need HTTPS for:

- **Passkeys** and the **installable app** (PWA). Both need a secure context; `http://localhost` is the only exception.
- **Kobo sync and OPDS**, because their passwords travel with every request (Kobo even puts it in the address).
- Cookies with the `Secure` flag. Tsundoku sets it when the request arrives over HTTPS or with `X-Forwarded-Proto: https`.

## The two settings that matter

| Variable | What to set |
|---|---|
| `TSUNDOKU_PUBLIC_URL` | The address people open, for example `https://books.example.com`. Passkeys are bound to its host name, the single sign-on redirect address and the Kobo addresses are built from it. Without it, Tsundoku uses the `Host` header of each request, so passkeys created under one host name do not work under another. |
| `TSUNDOKU_TRUSTED_PROXIES` | The address or network of your proxy, comma separated, for example `172.16.0.0/12` for a proxy in a Docker network. Only requests coming from there may set `X-Forwarded-For`. Without it, Tsundoku sees the proxy's address for every visitor, which breaks login throttling (all visitors share one budget) and the "signed-in devices" list. |

```yaml
    environment:
      TSUNDOKU_PUBLIC_URL: https://books.example.com
      TSUNDOKU_TRUSTED_PROXIES: 172.16.0.0/12
```

> **Note:** Do not trust more than you must. If the proxy's address is wrong or too wide, someone else could pick the address that login throttling sees. To find your Docker network, run `docker network inspect <network>`.

## What the proxy must pass on

- `Host`: keep the original host name. (Tsundoku does not read `X-Forwarded-Host`; set `TSUNDOKU_PUBLIC_URL` if your proxy rewrites it.)
- `X-Forwarded-For`: the client address.
- `X-Forwarded-Proto: https`: so cookies get the `Secure` flag.
- Large headers: a Kobo repeats its store's sync token in every request. If sync fails with "400 Request Header Or Cookie Too Large" or a 502, raise the proxy's header buffers (nginx example below).
- Request bodies of a few megabytes: profile pictures (up to 5 MiB), author portraits (up to 8 MiB) and cover uploads. nginx's default of 1 MB is too small.
- Range requests: downloads and comic pages support them; do not strip the `Range` header.
- `/.well-known/assetlinks.json`: must reach Tsundoku, because the [Android app](android-app.md) needs it for passkeys (and app versions 1.x for fullscreen). If another app on the same host serves `/.well-known/`, route this one path to Tsundoku.

Tsundoku uses ordinary HTTP requests. There are no WebSockets and no server-sent events, so no special proxy configuration is needed for them.

## Caddy

Caddy gets the certificate itself and sends the forwarding headers by default.

```text
books.example.com {
    reverse_proxy tsundoku:8080
}
```

## nginx

```nginx
server {
    listen 443 ssl;
    server_name books.example.com;
    # ssl_certificate and ssl_certificate_key: your certificate

    client_max_body_size 16m;

    # Kobo devices send large headers.
    proxy_buffer_size 128k;
    proxy_buffers 4 256k;
    proxy_busy_buffers_size 256k;

    location / {
        proxy_pass http://tsundoku:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

## Traefik

With the Docker provider, add labels to the Tsundoku service. The entry point and certificate resolver names are the ones from your Traefik configuration; Traefik sets the `X-Forwarded-*` headers itself.

```yaml
services:
  tsundoku:
    image: ghcr.io/tsundoku-shelf/tsundoku:latest
    labels:
      - traefik.enable=true
      - traefik.http.routers.tsundoku.rule=Host(`books.example.com`)
      - traefik.http.routers.tsundoku.entrypoints=websecure
      - traefik.http.routers.tsundoku.tls.certresolver=letsencrypt
      - traefik.http.services.tsundoku.loadbalancer.server.port=8080
    # no "ports": only Traefik talks to the container
```

## Not supported: a sub-path

Tsundoku must have its own host name (`https://books.example.com/`). It cannot be served under a path such as `https://example.com/books/`: the web app, the installable app's scope and the API all assume the root.

## Check that it works

1. Open your address in a browser; the address bar shows a valid certificate.
2. Sign in, then open **Account menu › My account** and look at **Signed-in devices** (German: **Kontomenü › Mein Konto**, **Angemeldete Geräte**). Your own address, not the proxy's, should be listed.
3. Add a passkey under **Sign-in and security**. If the browser offers none, see [Troubleshooting](troubleshooting.md#passkeys-do-not-work).

More background: [Authentication, behind a reverse proxy](../authentication.md#behind-a-reverse-proxy).
