# Installing ETCD Studio

*[Português](INSTALACAO.md)*

Download the package for your platform from the [releases page](https://github.com/chmenegatti/etcd-studio/releases/latest). Every release ships a `SHA256SUMS` file to verify the download.

| System | Package | Architectures |
|---|---|---|
| Ubuntu 24.04+, Debian 13+ | `etcd-studio_<version>_<arch>.deb` | amd64, arm64 |
| Fedora 40+ and RPM distributions with `webkitgtk6.0` | `etcd-studio-<version>-1.<arch>.rpm` | x86_64, aarch64 |
| Any Linux with GTK4 + WebKitGTK 6.0 | `etcd-studio_<version>_linux_<arch>.AppImage` | x86_64, aarch64 |
| Any Linux with Flatpak | `etcd-studio_<version>_linux_<arch>.flatpak` | x86_64, aarch64 |
| Windows 10/11 | `etcd-studio_<version>_windows_<arch>_portable.zip` | amd64, arm64 |
| macOS 12+ | `etcd-studio_<version>_macos_universal.dmg` | Intel and Apple Silicon |

## Verify the download

```bash
sha256sum --ignore-missing -c SHA256SUMS
```

On Windows (PowerShell): `Get-FileHash .\file.zip -Algorithm SHA256` and compare with the line in `SHA256SUMS`.

## Linux

### DEB (Ubuntu, Debian)

```bash
sudo apt install ./etcd-studio_0.1.0_amd64.deb
```

`apt` installs the dependencies (`libgtk-4-1`, `libwebkitgtk-6.0-4`). To update, click the version in the bottom-right corner of the app and then "Update to …" (asks for the administrator password), or install the new `.deb` the same way. To remove: `sudo apt remove etcd-studio`.

The package also installs the AppArmor profile `/etc/apparmor.d/etcd-studio` (see [The app does not open on Ubuntu](#the-app-does-not-open-on-ubuntu)).

### RPM (Fedora and derivatives)

```bash
sudo dnf install ./etcd-studio-0.1.0-1.x86_64.rpm
```

To remove: `sudo dnf remove etcd-studio`. Distributions without the `webkitgtk6.0` package can use the AppImage or the Flatpak.

### AppImage

```bash
chmod +x etcd-studio_0.1.0_linux_x86_64.AppImage
./etcd-studio_0.1.0_linux_x86_64.AppImage
```

Requires FUSE (on Ubuntu: `sudo apt install libfuse2t64`). Without FUSE: `./etcd-studio…AppImage --appimage-extract-and-run`. With update checks on, the app replaces the file with the new version and restarts.

### Flatpak

```bash
flatpak install --user ./etcd-studio_0.1.0_linux_x86_64.flatpak
flatpak run com.cesarmenegatti.etcdstudio
```

The GNOME runtime comes from Flathub (the command offers to install it). The package can access the network, your home folder (certificates, SSH keys, exports), the SSH agent, the keyring and the system tray. To update, install the new `.flatpak`.

### The app does not open on Ubuntu

On Ubuntu 23.10+ AppArmor blocks *user namespaces* for programs without a profile (`kernel.apparmor_restrict_unprivileged_userns=1`). WebKitGTK needs them to isolate the page (bubblewrap); without them, running from a terminal shows `bwrap: setting up uid map: Permission denied` and the app closes.

- **DEB**: the package ships the profile and loads it on install. If you installed an earlier version (up to 0.1.0), update to the current one.
- **AppImage or standalone binary**: the app warns on startup and shows the command with the right path. In short, create a profile pointing to the executable and load it:

```bash
sudo tee /etc/apparmor.d/etcd-studio >/dev/null <<'PROFILE'
abi <abi/4.0>,
include <tunables/global>
profile etcd-studio "/path/to/etcd-studio.AppImage" flags=(unconfined) {
  userns,
}
PROFILE
sudo apparmor_parser -r /etc/apparmor.d/etcd-studio
```

- **Flatpak**: not affected.

Do not use `WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1` as a fix: it turns off page isolation.

## Windows (portable)

1. Extract the `.zip` into a folder of yours (for example, `Documents\ETCD Studio`). Avoid `Program Files`: the app writes its data next to the executable and, without permission, shows an error and does not open.
2. Open `etcd-studio.exe`.

The `portable.txt` file next to the executable turns on portable mode: settings, data and logs live in the `data` folder right there. To take the app to another machine, copy the whole folder. Connection passwords stay in each machine's Windows Credential Manager and must be typed again. Delete `portable.txt` to use the user folder (`%AppData%`) instead.

Requires WebView2 (included in Windows 11 and up-to-date Windows 10).

**SmartScreen:** the executable is not digitally signed, so Windows may warn on first launch. Click **More info** → **Run anyway**. Check the SHA256 first.

With update checks on, the app downloads the new `.zip`, verifies the SHA256, replaces the executable and restarts; the `data` folder is kept.

## macOS

1. Open the `.dmg` and drag **ETCD Studio** to **Applications**.
2. The app is not notarized by Apple. The first time, right-click the app → **Open** → **Open**. On macOS 15+, if that option doesn't show up: **System Settings** → **Privacy & Security** → **Open Anyway**.

Or, in Terminal: `xattr -dr com.apple.quarantine "/Applications/ETCD Studio.app"`.

## Updates

Update checks are **off by default**: ETCD Studio never goes online on its own. In **Preferences → Updates** you can turn checks on or click **Check now**. It only queries the public GitHub releases API and sends none of your data.

| Installation | What happens with a new version |
|---|---|
| AppImage, Windows portable | Downloads, verifies the SHA256, replaces the executable and restarts |
| DEB, RPM, DMG | Downloads and verifies the package; you install it through the system |
| Flatpak | Notifies; install the new `.flatpak` |

Before restarting, the app asks if there are unsaved edits.

## Where data lives

| | Linux | Windows | macOS |
|---|---|---|---|
| Settings | `~/.config/etcd-studio` | `%AppData%\etcd-studio` | `~/Library/Application Support/etcd-studio` |
| Data (history, audit trail, monitoring) | `…/etcd-studio/data` | same | same |
| Logs | `~/.cache/etcd-studio/logs` | `%LocalAppData%\etcd-studio\logs` | `~/Library/Caches/etcd-studio/logs` |

On Windows portable everything lives in `data\` next to the executable. The `ETCD_STUDIO_HOME` variable puts everything in a folder of your choice. Passwords and private keys stay in the system keyring, never in these files.

## Requirements

- etcd with the v3 API (tested with 3.7).
- Linux: GTK4 and WebKitGTK 6.0 (Ubuntu 24.04+, Debian 13+, Fedora 40+).
- Windows 10 1809+ with WebView2.
- macOS 12+.
