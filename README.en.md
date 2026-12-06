# ETCD Studio

*[Português](README.md)*

Desktop manager for etcd v3 clusters on Linux, Windows and macOS. Every write goes through a Change Preview, with local history and an audit trail, and the app works offline.

![Explorer and editor](docs/screenshots/explorador.png)

![Key dependencies](docs/screenshots/dependencias.png)

## Features

- Connections with TLS, username/password (in the system keyring), environments (DEV, HML, PROD) and read-only mode enforced in the backend; built-in SSH tunnel with host key verification.
- Virtualized key tree, editor for JSON, YAML and text with a visual JSON editor, JSON Schema validation, templates and local key documentation.
- Change Preview before every batch write, typed confirmation in PROD, local edit history, MVCC revisions, audit trail.
- Search, import, export and backup; Environment Diff and synchronization between clusters.
- Cluster administration, monitoring with alerts, integrated terminal (an etcdctl subset, never a shell).
- Workspaces, automations (export, compare, sync, backup; scheduled while the app is open), dependency viewer.
- Command Palette, 15 themes, Portuguese and English UI.

**Website:** https://www.cesarmenegatti.com/etcd-studio/

**Install:** [docs/INSTALL.en.md](docs/INSTALL.en.md) (DEB, RPM, AppImage, Flatpak, Windows portable, DMG). Changes: [CHANGELOG.md](CHANGELOG.md) (in Portuguese). License: MIT.

## Development

Requirements: Go 1.26+, Node 22+, `wails3` v3.1, GTK4 + WebKitGTK 6.0 on Linux, Docker for the development etcd. See the commands in [README.md](README.md#desenvolvimento), the architecture in [ARCHITECTURE.md](ARCHITECTURE.md) and the decisions in [docs/adr/](docs/adr/). Most project documentation is written in Portuguese.
