## Installation

**One command** – detects the distribution and installs the package (Flatpak on Silverblue,
Bazzite & co.). Works on Fedora, Ubuntu/Debian and Arch, x86_64 and arm64:

```sh
curl -fsSL https://github.com/reschcloud/ip-tool-for-axis-linux/releases/latest/download/install.sh | sh
```

**Package from this release** – download the file for your distribution from the assets below:

```sh
sudo dnf install ./ip-tool-for-axis.x86_64.rpm          # Fedora (openSUSE: build from source)
sudo apt install ./ip-tool-for-axis.amd64.deb           # Ubuntu, Debian
sudo pacman -U ./ip-tool-for-axis-*.pkg.tar.zst         # Arch
flatpak install --user ./io.github.reschcloud.iptoolforaxis.x86_64.flatpak
```

**From source** – needs Go and the GTK4/libadwaita development packages (see the README):

```sh
make && sudo make install
```

## Updating

Run the install command again – it downloads the latest release and replaces the installed
version, keeping the settings and the list of manually added cameras:

```sh
curl -fsSL https://github.com/reschcloud/ip-tool-for-axis-linux/releases/latest/download/install.sh | sh
```

With packages, install the newer file the same way as the first time (`dnf`/`apt`/`pacman`
upgrade the installed package). For Flatpak, install the new bundle with `--reinstall` or run
`flatpak update`. A source build: `git pull && make && sudo make install`.

The app does not update itself; the **Update available** button in the header bar opens this
release page.

## Uninstalling

```sh
curl -fsSL https://github.com/reschcloud/ip-tool-for-axis-linux/releases/latest/download/install.sh | sh -s -- --uninstall
```

or `sudo dnf remove ip-tool-for-axis`, `sudo apt remove ip-tool-for-axis`,
`sudo pacman -R ip-tool-for-axis`, `flatpak uninstall io.github.reschcloud.iptoolforaxis`, or
`sudo make uninstall` for a source build.

## Verifying the download

The assets are listed in `SHA256SUMS`:

```sh
sha256sum -c SHA256SUMS
```

Version: menu → "About IP Tool for AXIS (Linux)" or `ip-tool-for-axis-cli version`.
