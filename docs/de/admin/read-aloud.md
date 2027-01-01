# Vorlesen mit Server-Stimmen

Mit den Stimmen ihres Geräts können sich Nutzer ohne jede Einrichtung Bücher vorlesen lassen (siehe
[Vorlesen](../user/reading.md#vorlesen)). Klingen die zu mechanisch, lass neben Tsundoku den Sprachdienst laufen: einen
zweiten, optionalen Container, der mit einem offenen Modell auf deiner eigenen Maschine spricht. Ein Cloud-Dienst ist
nicht beteiligt. Der Text eines Buchs geht von Tsundoku an diesen Container und sonst nirgendwohin.

**Gib seinen Port nicht ins Internet frei** (ein `ports:`-Eintrag ist nicht nötig): Nur Tsundoku spricht mit ihm.

## Welches Image

| Image | Stimmen | Braucht |
|---|---|---|
| `ghcr.io/tsundoku-shelf/tsundoku-voice:latest` | Pocket TTS | eine CPU, `amd64` oder `arm64` |
| `ghcr.io/tsundoku-shelf/tsundoku-voice:latest-cuda` | VoxCPM2 | eine NVIDIA-Grafikkarte, `amd64` |

Die Tags entsprechen denen von Tsundoku: `latest`, die Version und `edge`.

Gemessen auf 4 Kernen eines Xeon mit 2,1 GHz ohne Grafikkarte:

| Modell | Rechenzeit für eine Stunde Audio | Beim Vertonen ganzer Bücher | Arbeitsspeicher |
|---|---|---|---|
| Pocket TTS, klein (Standard) | etwa 47 Minuten | etwa 100 Minuten | etwa 2 GB |
| Pocket TTS, groß (`VOICE_POCKET_SIZE: large`) | etwa 2 Stunden | etwa 3 Stunden | etwa 3 bis 4 GB |
| VoxCPM2 | etwa 9 Stunden, ohne Grafikkarte also unbrauchbar | ebenso | etwa 8 GB Grafikspeicher auf einer Grafikkarte, laut Hersteller |

Das kleine Pocket ist schneller als das Zuhören und liest auf so einer Maschine ohne Pausen. Das große klingt besser,
ist dort aber langsamer als das Zuhören: Rechne mit Pausen zwischen Abschnitten von wenigen Sätzen. Jede benutzte Sprache braucht ihren
eigenen Speicher; höchstens zwei sind geladen. Erzeugtes Audio bleibt gespeichert, es erneut zu hören kostet
nichts. Hören mehrere gleichzeitig, teilen sie sich das eine Modell.

Mit Pocket achtet der Dienst auch auf den Text: Wörtliche Rede mit „flüsterte er“ oder „she shouted“ klingt entsprechend
(Deutsch und Englisch), Aussagesätze enden nicht mehr wie Fragen, gehetzte Stellen spricht er ruhiger (Deutsch und
Englisch) und an Satzzeichen pausiert er wie ein Hörbuchsprecher, und beim Vertonen ganzer Bücher werden verstümmelte
Abschnitte neu erzeugt. Dafür braucht es Spracherkennung: ein Modell von etwa 480 MB zum Herunterladen und ein zweites
von etwa 145 MB nur dort, wo Pocket nicht selbst sagen kann, wann ein Wort gesprochen wird (kleine Modelle außer Deutsch
und Englisch sowie seltene Fehlschläge). Zusammen kosten sie bis zu etwa 0,8 GB Arbeitsspeicher und zusätzliche
Rechenzeit. Speicher und Zeit stecken in der Tabelle. Abschalten lässt sich das mit `VOICE_ACTING: "off"`; Einzelheiten
stehen in der [Referenz](../../speech.md#following-the-text-pocket-voice_acting) (auf Englisch).

## Mit CPU

Füge den Dienst deiner `docker-compose.yml` hinzu und sag Tsundoku, wo er ist:

```yaml
services:
  tsundoku:
    # ... wie bisher
    environment:
      TSUNDOKU_VOICE_URL: http://voice:8000
      TSUNDOKU_VOICE_KEY: eine-lange-zufaellige-zeichenfolge

  voice:
    image: ghcr.io/tsundoku-shelf/tsundoku-voice:latest
    environment:
      VOICE_API_KEY: eine-lange-zufaellige-zeichenfolge # dieselbe
      VOICE_PRELOAD: de                                 # deine Hauptsprache: gleich nach dem Start bereit
      # VOICE_POCKET_SIZE: large
    volumes:
      - voice-data:/data
    security_opt:
      - no-new-privileges:true
    cap_drop:
      - ALL
    restart: unless-stopped

volumes:
  voice-data:
```

## Mit NVIDIA-Grafikkarte

Der Host braucht den Treiber und das
[NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html).

```yaml
services:
  tsundoku:
    # ... wie bisher
    environment:
      TSUNDOKU_VOICE_URL: http://voice:8000
      TSUNDOKU_VOICE_KEY: eine-lange-zufaellige-zeichenfolge

  voice:
    image: ghcr.io/tsundoku-shelf/tsundoku-voice:latest-cuda
    environment:
      VOICE_API_KEY: eine-lange-zufaellige-zeichenfolge
    volumes:
      - voice-data:/data
    deploy:
      resources:
        reservations:
          devices:
            - driver: nvidia
              count: 1
              capabilities: [gpu]
    restart: unless-stopped

volumes:
  voice-data:
```

## Erster Start

Die Modelle stecken nicht im Image. Der Dienst lädt sie von Hugging Face in sein Volume: beim kleinen Pocket etwa 220 MB
je Sprache, beim großen etwa 700 MB, bei VoxCPM2 etwa 5 GB. Pocket lädt außerdem einmalig bis zu etwa 630 MB für die
Spracherkennung. Bis das erledigt ist, kann der erste Satz fehlschlagen; versuch es erneut. `docker compose logs voice`
zeigt, was er gerade tut. Ein Ordner des Hosts statt des Volumes muss für Benutzer 1000 beschreibbar sein.

Im Reader stehen die Stimmen des Servers nun oben unter **Server** und werden benutzt, solange niemand eine andere
wählt.

## Ganze Bücher vertonen

Bibliothekare und Administratoren können ein [ganzes Buch vertonen](../user/reading.md#vertonte-bücher) lassen, um es
ohne Pausen und offline zu hören. Tsundoku erzeugt im Hintergrund ein Buch nach dem anderen, immer ein paar Sätze auf einmal, und macht nach
einem Neustart von selbst weiter. Hört jemand etwas, das erst erzeugt werden muss, hält die Vertonung an und geht
45 Sekunden nach dem letzten weiter.

Bücher, die mit einer früheren Version von Tsundoku vertont wurden, klingen neu vertont besser: Lösche die Vertonung auf
der Seite des Buchs und starte sie neu.

- **Zeit:** siehe die Tabelle oben. Ein Buch von zehn Stunden dauert mit dem kleinen Pocket auf so einer Maschine etwa
  17 Stunden, mit dem großen etwa 30, dazu kommen kurze Pausen, die Tsundoku einlegt, um der Maschine Luft zu lassen.
- **Platz:** etwa 36 MB je Stunde Audio mit Pocket und 43 MB mit VoxCPM2, in `<data>/narrations`. Das Audio bleibt, bis es
  jemand auf der Seite des Buchs löscht, und zählt nicht zu `TSUNDOKU_VOICE_CACHE_MB`.
- **Last:** Der Sprachdienst nutzt die Prozessorkerne, die er bekommt. Sollen andere Dienste auf der Maschine Vorrang haben,
  gib ihm weniger Gewicht oder weniger Kerne:

```yaml
  voice:
    # ... wie oben
    cpu_shares: 256   # ein Viertel des üblichen Gewichts, nur wenn der Prozessor ausgelastet ist
    # cpus: 2         # oder nie mehr als zwei Kerne; dann wird auch das normale Vorlesen langsamer
```

## Einstellungen in Tsundoku

| Variable | Standard | Bedeutung |
|---|---|---|
| `TSUNDOKU_VOICE_URL` | keine (aus) | Adresse des Sprachdienstes. |
| `TSUNDOKU_VOICE_KEY` | keine | Sein Token, dort `VOICE_API_KEY`. |
| `TSUNDOKU_VOICE_CACHE_MB` | `2048` | Größengrenze für das gespeicherte Audio in `<data>/cache/speech`. |

Alle Einstellungen des Dienstes und beide Schnittstellen stehen in der [Referenz](../../speech.md) (auf Englisch).

## Lizenzen der Stimmen

- Pocket TTS: Die Modellgewichte stammen von [Kyutai](https://kyutai.org/) und stehen unter
  [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). Gibst du das Audio weiter, nenne sie. Die Lizenzen der
  einzelnen Stimmen stehen unter [kyutai/tts-voices](https://huggingface.co/kyutai/tts-voices).
- VoxCPM2 von OpenBMB: Apache-2.0.
- Spracherkennung, selbst nicht zu hören: Whisper von OpenAI, von Systran für faster-whisper umgewandelt, MIT.
