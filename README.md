# herd

GitOps for [Quadlets][quadlet]. Sync container definitions from a git repo to your system.

[Quadlet][quadlet] is a [Podman][podman] feature that lets you define containers, volumes, networks, and pods as [systemd][systemd] unit files. **herd** keeps those definitions in a git repo and continuously syncs them to your machine.

## Install

```bash
go install github.com/jbpratt/herd/cmd/herd@latest
```

## Quick Start

1. Create a git repo with your quadlet files and a herd manifest:

```
my-infra/
├── herds/
│   └── web.yaml
├── nginx.container
└── nginx-data.volume
```

2. Write your [Quadlet][quadlet] files. A `.container` file describes a container as a systemd unit:

```ini
# nginx.container
[Unit]
Description=Nginx web server

[Container]
Image=docker.io/nginx:latest
PublishPort=8080:80
Volume=nginx-data.volume:/usr/share/nginx/html:ro

[Install]
WantedBy=default.target
```

A `.volume` file defines a Podman volume:

```ini
# nginx-data.volume
[Volume]
```

Other supported types include `.network`, `.pod`, `.kube`, `.image`, and `.build` — see the [Quadlet docs][quadlet] for details.

3. Define which quadlets belong to a herd in `herds/web.yaml`:

```yaml
apiVersion: v1alpha1
kind: Herd
name: web-stack
quadlets:
  - nginx.container
  - nginx-data.volume
```

4. Run herd to sync:

```bash
herd sync --repo https://github.com/you/my-infra.git --herds web-stack
```

Quadlet files are synced to `~/.config/containers/systemd` (or `/etc/containers/systemd` as root).

## Flags

```
--repo URL          git repo URL (required)
--herds name,name   comma-separated herd names (required)
--interval 30s      poll interval (default 30s)
--once              run once and exit
--dry-run           show changes without applying
--branch main       git branch (default main)
--quadlet-dir PATH  target directory for quadlet files
```

## Run as a Service

See [examples/herd.service](examples/herd.service) for a systemd unit file.

[quadlet]: https://docs.podman.io/en/latest/markdown/podman-systemd.unit.5.html
[podman]: https://podman.io/
[systemd]: https://systemd.io/
