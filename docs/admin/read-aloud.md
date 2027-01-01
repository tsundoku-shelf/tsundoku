# Read aloud with server voices

Readers can have books read to them by the voices of their device without any setup (see
[Read aloud](../user/reading.md#read-aloud)). If those sound too mechanical, run the voice service next to Tsundoku:
a second, optional container that speaks with an open model on your own machine. No cloud service is involved. The
text of a book goes from Tsundoku to this container and nowhere else.

**Do not publish its port to the internet** (no `ports:` entry is needed): only Tsundoku talks to it.

## Which image

| Image | Voices | Needs |
|---|---|---|
| `ghcr.io/tsundoku-shelf/tsundoku-voice:latest` | Pocket TTS | a CPU, `amd64` or `arm64` |
| `ghcr.io/tsundoku-shelf/tsundoku-voice:latest-cuda` | VoxCPM2 | an NVIDIA GPU, `amd64` |

The tags follow Tsundoku's: `latest`, the version and `edge`.

Measured on 4 cores of a 2.1 GHz Xeon without a GPU:

| Model | Computing time for one hour of audio | When narrating a whole book | Memory |
|---|---|---|---|
| Pocket TTS, small (default) | about 47 minutes | about 100 minutes | about 2 GB |
| Pocket TTS, large (`VOICE_POCKET_SIZE: large`) | about 2 hours | about 3 hours | about 3 to 4 GB |
| VoxCPM2 | about 9 hours, so not usable without a GPU | the same | about 8 GB of video memory on a GPU, according to its makers |

Small Pocket is faster than listening, so it reads without pauses on such a machine. Large Pocket sounds better but is
slower than listening there: expect pauses between passages of a few sentences. Every language that is in use takes its own memory; at
most two are loaded. Generated audio is kept, so hearing it again costs nothing. Several people listening at once
share the one model.

With Pocket, the service also follows the text: direct speech tagged "flüsterte er" or "she shouted" sounds like it
(German and English), statements no longer end like questions, it slows down rushed phrases (German and English) and
pauses at punctuation like an audiobook reader, and when a whole book is narrated, garbled passages are made again. This
needs speech recognition: a model of about 480 MB to download, and a second of about 145 MB only where Pocket cannot
tell itself when a word is spoken (small models other than German and English, and rare failures). Together they take up
to about 0.8 GB of memory, and computing time. Memory and time are in the table. To switch it off, set `VOICE_ACTING:
"off"`; details are in the [reference](../speech.md#following-the-text-pocket-voice_acting).

## With a CPU

Add the service to your `docker-compose.yml` and tell Tsundoku where it is:

```yaml
services:
  tsundoku:
    # ... as before
    environment:
      TSUNDOKU_VOICE_URL: http://voice:8000
      TSUNDOKU_VOICE_KEY: choose-a-long-random-string

  voice:
    image: ghcr.io/tsundoku-shelf/tsundoku-voice:latest
    environment:
      VOICE_API_KEY: choose-a-long-random-string # the same
      VOICE_PRELOAD: de                          # your main language: ready right after the start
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

## With an NVIDIA GPU

The host needs the driver and the
[NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html).

```yaml
services:
  tsundoku:
    # ... as before
    environment:
      TSUNDOKU_VOICE_URL: http://voice:8000
      TSUNDOKU_VOICE_KEY: choose-a-long-random-string

  voice:
    image: ghcr.io/tsundoku-shelf/tsundoku-voice:latest-cuda
    environment:
      VOICE_API_KEY: choose-a-long-random-string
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

## First start

The models are not in the image. The service downloads them from Hugging Face into its volume: about 220 MB per language
for small Pocket, about 700 MB for large, and about 5 GB for VoxCPM2. Pocket also downloads up to about 630 MB once for
speech recognition. Until that is done, the first sentence may fail; try again. `docker compose logs voice` shows what
it is doing. A folder of the host instead of the volume has to be writable by user 1000.

In the reader, the server's voices are now listed first, under **Server**, and are used unless a reader picks another
one.

## Narrating whole books

Librarians and administrators can have a [whole book narrated](../user/reading.md#narrated-books) ahead of time, for
listening without pauses and offline. Tsundoku generates one book at a time, a few sentences at a time, in the background. It
continues by itself after a restart. While somebody listens to audio that has to be generated, the narration
stops and goes on 45 seconds after the last one.

Books narrated with an earlier version of Tsundoku sound better when narrated again: delete the narration on the page
of the book and start it anew.

- **Time:** see the table above. A book of ten hours takes small Pocket about 17 hours on such a machine, large Pocket about 30, plus short breaks
  that Tsundoku makes to leave the machine some air.
- **Space:** about 36 MB per hour of audio with Pocket and 43 MB with VoxCPM2, in `<data>/narrations`. It is kept until
  somebody deletes it on the page of the book, and does not count towards `TSUNDOKU_VOICE_CACHE_MB`.
- **Load:** the voice service uses the processor cores it gets. If other services on the machine should go first, give it a
  lower weight, or fewer cores:

```yaml
  voice:
    # ... as above
    cpu_shares: 256   # a quarter of the usual weight, only when the processor is busy
    # cpus: 2         # or never more than two cores; live reading gets slower too
```

## Settings of Tsundoku

| Variable | Default | Meaning |
|---|---|---|
| `TSUNDOKU_VOICE_URL` | none (off) | Address of the voice service. |
| `TSUNDOKU_VOICE_KEY` | none | Its token, `VOICE_API_KEY` there. |
| `TSUNDOKU_VOICE_CACHE_MB` | `2048` | Size limit of the cached audio in `<data>/cache/speech`. |

All settings of the service and both APIs are in the [reference](../speech.md).

## Licences of the voices

- Pocket TTS: the model weights are by [Kyutai](https://kyutai.org/), licensed under
  [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). If you pass its audio on, name them. The licences of the
  single voices are listed at [kyutai/tts-voices](https://huggingface.co/kyutai/tts-voices).
- VoxCPM2 by OpenBMB: Apache-2.0.
- Speech recognition, not heard itself: Whisper by OpenAI, converted by Systran for faster-whisper, MIT.
