# Reverse-Proxy und HTTPS

Tsundoku selbst spricht auf Port 8080 unverschlüsseltes HTTP. Für alles außerhalb deines Heimnetzes setzt du einen Reverse-Proxy davor, der HTTPS terminiert (Caddy, nginx, Traefik und so weiter).

HTTPS brauchst du für:

- **Passkeys** und die **installierbare App** (PWA). Beide brauchen einen sicheren Kontext; `http://localhost` ist die einzige Ausnahme.
- **Kobo-Sync und OPDS**, weil ihre Passwörter bei jeder Anfrage mitreisen (beim Kobo steckt es sogar in der Adresse).
- Cookies mit dem `Secure`-Flag. Tsundoku setzt es, wenn die Anfrage per HTTPS oder mit `X-Forwarded-Proto: https` ankommt.

## Die zwei Einstellungen, auf die es ankommt

| Variable | Was du einträgst |
|---|---|
| `TSUNDOKU_PUBLIC_URL` | Die Adresse, die die Leute öffnen, zum Beispiel `https://books.example.com`. Passkeys sind an ihren Hostnamen gebunden, auch die Weiterleitungsadresse für Single Sign-on und die Kobo-Adressen werden daraus gebildet. Ohne sie nutzt Tsundoku den `Host`-Header jeder Anfrage, Passkeys von einem Hostnamen funktionieren dann nicht unter einem anderen. |
| `TSUNDOKU_TRUSTED_PROXIES` | Adresse oder Netzwerk deines Proxys, mehrere durch Komma getrennt, zum Beispiel `172.16.0.0/12` für einen Proxy in einem Docker-Netzwerk. Nur Anfragen von dort dürfen `X-Forwarded-For` setzen. Ohne die Angabe sieht Tsundoku bei jedem Besucher die Adresse des Proxys; das stört die Anmeldedrosselung (alle Besucher teilen sich ein Kontingent) und die Liste der angemeldeten Geräte. |

```yaml
    environment:
      TSUNDOKU_PUBLIC_URL: https://books.example.com
      TSUNDOKU_TRUSTED_PROXIES: 172.16.0.0/12
```

> **Hinweis:** Vertraue nicht mehr als nötig. Ist die Adresse des Proxys falsch oder zu weit gefasst, könnte jemand anderes die Adresse bestimmen, die die Anmeldedrosselung sieht. Dein Docker-Netzwerk findest du mit `docker network inspect <netzwerk>`.

## Was der Proxy weitergeben muss

- `Host`: den ursprünglichen Hostnamen behalten. (Tsundoku liest `X-Forwarded-Host` nicht; setze `TSUNDOKU_PUBLIC_URL`, wenn dein Proxy den Host umschreibt.)
- `X-Forwarded-For`: die Adresse des Clients.
- `X-Forwarded-Proto: https`: damit Cookies das `Secure`-Flag bekommen.
- Große Header: Ein Kobo schickt das Sync-Token seines Stores bei jeder Anfrage mit. Scheitert der Sync mit "400 Request Header Or Cookie Too Large" oder einem 502, erhöhe die Header-Puffer des Proxys (nginx-Beispiel unten).
- Anfragekörper von einigen Megabyte: Profilbilder (bis 5 MiB), Autorenporträts (bis 8 MiB) und Cover-Uploads. Das nginx-Standardlimit von 1 MB ist zu klein.
- Range-Anfragen: Downloads und Comic-Seiten unterstützen sie; entferne den `Range`-Header nicht.
- `/.well-known/assetlinks.json`: muss bei Tsundoku ankommen, denn die [Android-App](android-app.md) braucht die Datei für Passkeys (und App-Versionen 1.x für das Vollbild). Liefert eine andere Anwendung auf demselben Host `/.well-known/` aus, leite diesen einen Pfad an Tsundoku weiter.

Tsundoku nutzt gewöhnliche HTTP-Anfragen. Es gibt keine WebSockets und keine Server-Sent Events, dafür ist also keine besondere Proxy-Konfiguration nötig.

## Caddy

Caddy holt das Zertifikat selbst und sendet die Weiterleitungs-Header standardmäßig.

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
    # ssl_certificate und ssl_certificate_key: dein Zertifikat

    client_max_body_size 16m;

    # Kobo-Geräte senden große Header.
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

Mit dem Docker-Provider hängst du Labels an den Tsundoku-Service. Die Namen von Entrypoint und Certificate-Resolver stammen aus deiner Traefik-Konfiguration; Traefik setzt die `X-Forwarded-*`-Header selbst.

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
    # kein "ports": nur Traefik spricht mit dem Container
```

## Nicht unterstützt: ein Unterpfad

Tsundoku braucht einen eigenen Hostnamen (`https://books.example.com/`). Unter einem Pfad wie `https://example.com/books/` lässt es sich nicht betreiben: Die Web-App, der Geltungsbereich der installierbaren App und die API gehen alle vom Stammpfad aus.

## Prüfen, ob es klappt

1. Öffne deine Adresse im Browser; die Adresszeile zeigt ein gültiges Zertifikat.
2. Melde dich an und öffne **Kontomenü › Mein Konto**, dort **Angemeldete Geräte**. Hier sollte deine eigene Adresse stehen, nicht die des Proxys.
3. Füge unter **Anmeldung und Sicherheit** einen Passkey hinzu. Bietet der Browser keinen an, siehe [Fehlersuche](troubleshooting.md#passkeys-funktionieren-nicht).

Mehr Hintergrund (auf Englisch): [Authentication, behind a reverse proxy](../../authentication.md#behind-a-reverse-proxy).
