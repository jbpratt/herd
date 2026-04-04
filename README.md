# herd

GitOps for Quadlets. Sync container definitions from a git repo to your system.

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

2. Define which quadlets belong to a herd in `herds/web.yaml`:

```yaml
apiVersion: v1alpha1
kind: Herd
name: web-stack
quadlets:
  - nginx.container
  - nginx-data.volume
```

3. Run herd to sync:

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
