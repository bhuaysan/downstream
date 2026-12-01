# Docker

The image is published as `ghcr.io/bhuaysan/downstream` for `linux/amd64` and `linux/arm64`. It contains `par2`, `unrar` and `7z`. Tags: `latest` and each version (`0.0.1`); changes are listed in [CHANGELOG.md](../CHANGELOG.md).

```sh
curl -fsSL -o docker-compose.yml https://raw.githubusercontent.com/bhuaysan/downstream/main/docker-compose.example.yml
printf 'DOWNSTREAM_UID=%s\nDOWNSTREAM_GID=%s\n' "$(id -u)" "$(id -g)" >> .env
mkdir -p data downloads
docker compose up -d
```

Then open <http://localhost:8080>. To update, run `docker compose pull` and `docker compose up -d`.

## Users, volumes and SELinux

- The container runs as the user and group in `.env`, so `./data` and `./downloads` stay owned by you and you can read the API key and finished downloads directly. Without `.env` it runs as `1000:1000`. `.env` is ignored by git. The `printf` line appends to `.env`; if the file already sets `DOWNSTREAM_UID` or `DOWNSTREAM_GID`, edit those lines instead.
- The volumes carry `:z` so that SELinux (Fedora, RHEL) lets the container write to them; on other systems the flag does nothing.
- The example targets rootful Docker. With rootless Docker or Podman, container uids map to subuids on the host, so set `DOWNSTREAM_UID`/`DOWNSTREAM_GID` to a uid that can write the folders there (for rootless Docker, `0:0` is your own host user). The Compose example has not been tested on rootless engines.

## Folders and API key

- `/data` holds the database, the API key and, by default, the download folders. Read the key with `cat data/api_key` or `docker compose exec downstream cat /data/api_key`.
- `/downloads` is there for finished downloads you want outside the data folder. Pick for example `/downloads/complete` as the completed folder in **Settings → Paths**.
- To set your own API key instead of a generated one, add `DOWNSTREAM_API_KEY` (at least 16 characters) to the service's `environment`.
- The image sets `DOWNSTREAM_LISTEN=:8080` and `DOWNSTREAM_DATA_DIR=/data`. They win over `listen` and `data_dir` in a `config.yaml` you put in `/data`; the other keys there still apply.

## Time zone

Log times are in UTC unless you set `TZ`. The image includes the time zone database, so set `TZ` to a zone name such as `Europe/Berlin` in the service's `environment`. The Compose example has a commented `TZ` line for this.

## Build the image yourself

From a clone, run `make docker`. It tags the image as `downstream:<git version>` and `downstream:latest`; set `image: downstream:latest` in your `docker-compose.yml` to use it. How a release is published is described in [releasing.md](releasing.md).
