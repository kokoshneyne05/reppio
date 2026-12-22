# Appleseum
[README на русском](README_RU.md) · [Apache License 2.0](LICENSE)

🚀 The apps you need are here. Even apps missing from the App Store and your "purchases" — install them on iPhone/iPad without a cable.

**Discussions & links:** [4PDA (RU)](https://4pda.to/forum/index.php?showtopic=1131178)

## Contents

1. [Why use Appleseum](#1-why-use-appleseum)
2. [Ways to use Appleseum](#2-modes)
   - [2.1. Local mode](#2.1-local-mode)
     - [2.1.1. Local mode: two devices](#2.1.1-two-devices)
     - [2.1.2. Local mode: one device](#2.1.2-on-device)
   - [2.2. Public server](#2.2-public-server)
3. [Install](#3-install)
   - [3.1. Windows](#3.1-windows)
   - [3.2. macOS, Linux, iOS/iPadOS or Android](#3.2-unix)
   - [3.3. Docker](#3.3-docker)
   - [3.4. Updating the utility](#3.4-updates)
4. [Using Appleseum after launch](#4-usage)
5. [Launch options](#5-options)
6. [FAQ](#6-faq)
7. [Similar projects & references](#7-similar-projects-and-references)
8. [Third-Party Dependencies](#8-third-party-dependencies)
9. [Contributing](#9-contributing)

## <a name="1-why-use-appleseum"></a> [1.](#1-why-use-appleseum) Why use Appleseum
Appleseum is a utility for installing apps unavailable in the App Store on your iPhone/iPad without a cable — even if they were never in your "purchases". No jailbreak, periodic reinstallation/re-signing, or similar workarounds are required.

Typical situations:
- You move to a new iPhone/iPad, but apps you need do not transfer: they have been delisted from the App Store;
- You accidentally offload an app and cannot reinstall it;
- The app was never in your purchase history, but it is available in [Appleseum Store](https://github.com/hyperion-cs/appleseum-store) or as an `.ipa` file.

> [!WARNING]
> Appleseum is not an official Apple utility. Use it at your own risk; the authors accept no responsibility for any problems.
>
> If you plan to sign in to an Apple account, make sure you are using the original version of Appleseum from this repository. Avoid copies on unfamiliar websites or access provided by strangers: a modified version could capture the credentials you enter and give others access to the account.

![Appleseum](static/images/store_eng.png)

## <a name="2-modes"></a> [2.](#2-modes) Ways to use Appleseum
Appleseum consists of a [server component](https://en.wikipedia.org/wiki/Web_server) and a web interface that opens in the built-in Safari browser on the iPhone or iPad you want to install apps on. Whether you need another device depends on the mode — you can choose whichever is most convenient for you (a cable is never needed):

### <a name="2.1-local-mode"></a> [2.1.](#2.1-local-mode) Local mode
> [!WARNING]
> For safe access over a local network, use your home network, which you control and trust. In both local modes, the web interface uses [http](https://en.wikipedia.org/wiki/HTTP) without encrypting all traffic. Appleseum checks the request's `Host` to protect against [DNS rebinding](https://en.wikipedia.org/wiki/DNS_rebinding), but an attacker carrying out a [man-in-the-middle attack](https://en.wikipedia.org/wiki/Man-in-the-middle_attack) within the network could replace the http page and steal your Apple account credentials if you enter them to sign in.

> [!NOTE]
> <a name="2.1-ish-notes"></a> When running Appleseum's server component on an iPhone/iPad through iSH:
> - Make sure Airplane Mode and your [VPN](https://en.wikipedia.org/wiki/Virtual_private_network) are off before starting Appleseum and remain off while it is running;
> - To run in the background, Appleseum uses [iSH's standard location-based mechanism](https://github.com/ish-app/ish/wiki/Running-in-background) (the utility does not use location data in any way, which you can verify in the [source code](backend/cmd/appleseum/ish.go)). Allow location and Local Network access if prompted; even with these permissions, the OS may stop iSH after a while;
> - In this mode, the utility may run more slowly due to [emulation](https://en.wikipedia.org/wiki/Emulator) of 32-bit x86 code (`linux/386`).

### <a name="2.1.1-two-devices"></a> [2.1.1.](#2.1.1-two-devices) Local mode: two devices
This is the main, recommended option. Both devices must be on the same local wireless network; usually, connecting them to the same Wi-Fi access point is enough.

#### <a name="2.1.1.1-server-device"></a> First device: server component
Any device running Windows, macOS, Linux, iOS/iPadOS (via [iSH](https://github.com/ish-app/ish)) or Android (via [Termux](https://en.wikipedia.org/wiki/Termux)) will work — for example, a home computer, a laptop or another iPhone (such as your old one). For most users, a computer is the easiest place to run it.

[Install](#3-install) and start Appleseum. Links to the web interface should appear in the terminal output; you will need them in the next step.

#### <a name="2.1.1.2-target-device"></a> Second device: iPhone/iPad where you need the apps
When available, Appleseum prints `http://appleseum.local:8080` (via [mDNS](https://en.wikipedia.org/wiki/Multicast_DNS)) and a QR code in the terminal; scan the QR code or open that link in Safari first. Otherwise, choose a link with an address in your wireless network's [subnet](https://en.wikipedia.org/wiki/Subnetwork) and open it in Safari. The printed list is only a hint — especially in containers or multi-interface setups, it may omit reachable addresses or include addresses unavailable from your device, so try the listed links one by one if needed. For the next steps, see [how to use Appleseum after launch](#4-usage).

### <a name="2.1.2-on-device"></a> [2.1.2.](#2.1.2-on-device) Local mode: one device
The server component runs on the same iPhone/iPad where you need the apps. Install [iSH from the App Store](https://apps.apple.com/us/app/ish-shell/id1436902243) and [install Appleseum](#3.2-unix) inside it.

For one-tap launch, tap the "TAP HERE" link in the installer output, add the suggested shortcut in the Shortcuts app and pin it to your Home Screen (press and hold the shortcut → Share → Add to Home Screen). On first launch, iOS will ask to allow the shortcut to connect to `127.0.0.1` (the local address of this device where iSH runs) — tap "Allow". You can also start the utility manually in the terminal and open the first link from its output in Safari. Keep the [conditions for running iSH in the background](#2.1-ish-notes) in mind; for the next steps, see [section 4](#4-usage).

### <a name="2.2-public-server"></a> [2.2.](#2.2-public-server) Public server
This mode is for a group of people you trust (family, friends or colleagues) and for your own access "from anywhere". For secure operation, access is available only over [https](https://en.wikipedia.org/wiki/HTTPS) (a valid [https certificate](https://en.wikipedia.org/wiki/Public_key_certificate) is required).

A typical scenario: someone hands you an iPhone and asks you to restore [apps delisted from the App Store](#1-why-use-appleseum). On that device, you open your personal server running Appleseum in Safari and quickly solve the problem. No extra software (including iSH) or other devices nearby are needed, and the happy owner declares you a tech wizard.

> [!WARNING]
> Features of this mode:
> - Not designed for heavy workloads or large-scale use by the general public; in particular, Apple may restrict or block access if too many requests come from one server;
> - Safety depends on the server operator.

#### <a name="2.2.1-server-device"></a> First device: server component
The server can be located anywhere, for example on the internet.

[Install](#3-install) and start Appleseum in public mode:
- **Executable:** add `--public` to the launch command;
- **Docker:** place `--public` after the image name in `docker run`;
- **Docker Compose:** use the ready-made [compose.public.yaml](compose.public.yaml):
  ```sh
  curl -fsSLo compose.public.yaml https://raw.githubusercontent.com/hyperion-cs/appleseum/main/compose.public.yaml
  docker compose -f compose.public.yaml up -d
  ```

Set up a [reverse proxy](https://en.wikipedia.org/wiki/Reverse_proxy) for https access. It must forward requests to Appleseum's http port (`8080` by default), preserving the external hostname and port. Keep Appleseum's http port accessible only to the proxy. With the provided `compose.public.yaml` settings, the proxy connects to `127.0.0.1:8080` on the device running Docker.

#### <a name="2.2.2-target-device"></a> Second device: iPhone/iPad where you need the apps
It must have network connectivity to the server. Open the server's configured https address in Safari. For the next steps, see [how to use Appleseum after launch](#4-usage).

#### <a name="2.2.3-sign-in-data-and-access"></a> Sign-in data and access
Unlike in the local modes, you sign in to an Apple account separately for each browser session. Sign-in is also required to upload existing [`.ipa` files](https://en.wikipedia.org/wiki/.ipa). Clearing your browser's data removes the [key used to decrypt saved passwords](#6.2-account-data), so you will need to sign in again.

The administrator's login and temporary password appear in the server's terminal output, or `docker logs appleseum` for Docker. The administrator's password changes after each restart. Appleseum supports [launch options](#5-options); use `--help` to see the list.

## <a name="3-install"></a> [3.](#3-install) Install
Assuming you have already [chosen a mode](#2-modes), you should now "install" Appleseum's server component: in general, you can simply download and run the appropriate executable from the [latest release](https://github.com/hyperion-cs/appleseum/releases/latest).

Minimum requirements for the server device (for the target iPhone/iPad, see [section 6.8](#6.8-compatibility)):

| OS | Requirements | Release archive |
| -- | ------------ | --------------- |
| Windows | Windows 10 or later; x64 | `windows-amd64` |
| macOS | macOS 13 Ventura or later; arm64, amd64 | `darwin-arm64`, `darwin-amd64` |
| Linux | Kernel 3.2 or later; amd64 (x64/x86_64), arm64 | `linux-amd64`, `linux-arm64` |
| iOS/iPadOS | iOS/iPadOS 11 or later, via [iSH](https://apps.apple.com/us/app/ish-shell/id1436902243) | `ios-ish` |
| Android | Android 7.0 or later, via [Termux](https://github.com/termux/termux-app/releases); arm64 | `android-arm64` |

> [!NOTE]
> As shown above, prebuilt binaries are provided for the most common platforms. For other architectures and operating systems, you can try building Appleseum [from source](#6.12-build-from-source).

Alternatively, you can "install" the utility from the command line or use Docker:

<details>
<summary>Environment variables</summary>

| Variable | Platform | Default | Description |
| -------- | -------- | ------- | ----------- |
| `APPLESEUM_INSTALL_DIR` | Windows, Unix | Windows: `%LOCALAPPDATA%\Appleseum`<br>macOS, Linux, iSH: `~/.local/bin`<br>Android (Termux): `$PREFIX/bin` | Target directory for the executable. |
| `APPLESEUM_ADD_PATH` | Windows | `1` | Set to `0` to skip adding the installation directory to `PATH` (the Unix installer never modifies `PATH`). |
| `APPLESEUM_ISH_LAUNCHER` | Unix (iSH) | `1` | Set to `0` to disable one-tap launch setup in iSH (on reinstall, stops and removes an existing one). |

Examples:
- **Windows (PowerShell):**
  ```powershell
  $env:APPLESEUM_INSTALL_DIR='C:\Appleseum'; $env:APPLESEUM_ADD_PATH='0'; irm https://raw.githubusercontent.com/hyperion-cs/appleseum/main/install/windows.ps1 | iex
  ```
- **macOS, Linux, iOS/iPadOS or Android:**
  ```sh
  u=https://raw.githubusercontent.com/hyperion-cs/appleseum/main/install/unix.sh; (curl -fsSL $u || wget -qO- $u) | APPLESEUM_INSTALL_DIR="$HOME/bin" sh
  ```

</details>

### <a name="3.1-windows"></a> [3.1.](#3.1-windows) Windows
Open PowerShell and paste:
```powershell
irm https://raw.githubusercontent.com/hyperion-cs/appleseum/main/install/windows.ps1 | iex
```

The installer will show the command for future launches.

### <a name="3.2-unix"></a> [3.2.](#3.2-unix) macOS, Linux, iOS/iPadOS or Android
On iOS/iPadOS, use [iSH](https://apps.apple.com/us/app/ish-shell/id1436902243); on Android, use [Termux](https://github.com/termux/termux-app/releases).

Open the terminal and run:
```sh
u=https://raw.githubusercontent.com/hyperion-cs/appleseum/main/install/unix.sh; (curl -fsSL $u || wget -qO- $u) | sh
```

The installer will show how to launch Appleseum.
<br>
<details>
<summary>iSH: extra options in one-tap launch mode</summary>
Put the options in `~/.config/appleseum/launcher.args` (respects `XDG_CONFIG_HOME`; `--http` cannot be overridden).
</details>

### <a name="3.3-docker"></a> [3.3.](#3.3-docker) Docker
#### <a name="3.3.1-docker-run"></a> [3.3.1.](#3.3.1-docker-run) Run with `docker run`
Run with Docker using host networking:
```sh
docker run -d --name appleseum --network host \
  -v appleseum-data:/data ghcr.io/hyperion-cs/appleseum:latest
```
> [!NOTE]
> On Docker Desktop, `--network host` requires version 4.34 or later. Under **Settings → Network**, make sure [**Enable host networking**](https://docs.docker.com/engine/network/drivers/host/#docker-desktop) is checked. If you enable it, select **Apply and restart**.

Or publish the ports explicitly:
```sh
docker run -d --name appleseum -p 8080:8080 -p 8443:8443 \
  -v appleseum-data:/data ghcr.io/hyperion-cs/appleseum:latest
```

To see the links to the web interface, check the utility's output:
```sh
docker logs appleseum
```

Your downloads and settings are stored in the `appleseum-data` volume,
which is preserved when you remove the container.
`docker stop appleseum` stops the server; `docker start appleseum` starts it again.

#### <a name="3.3.2-docker-compose"></a> [3.3.2.](#3.3.2-docker-compose) Run with Docker Compose
Basic Compose templates are provided, and you can edit them to suit your needs. For local mode, download the file and start the server:
```sh
curl -fsSLo compose.local.yaml https://raw.githubusercontent.com/hyperion-cs/appleseum/main/compose.local.yaml
docker compose -f compose.local.yaml up -d
```
> [!NOTE]
> If you use Docker Desktop, the `network_mode: host` setting in `compose.local.yaml` requires version 4.34 or later. Under **Settings → Network**, make sure [**Enable host networking**](https://docs.docker.com/engine/network/drivers/host/#docker-desktop) is checked. If you enable it, select **Apply and restart**.

For [public mode](#2.2-public-server), use the `compose.public.yaml` template.
Both files use the same `appleseum-data` volume. The container restarts with Docker. When switching from `docker run` to Compose, stop and remove the previous
`appleseum` container.

### <a name="3.4-updates"></a> [3.4.](#3.4-updates) Updating the utility
- **Executable:** stop the utility and rerun the installer or manually replace the executable. The installer replaces only that file and does not delete your data folder. Run the new version with the same data folder to keep your library and settings;
- **Docker:** update the image and recreate the container with the same volume and launch options. With Compose, repeat your previous launch command, adding `--pull always` to fetch the new image.

When the new version starts, Appleseum will automatically update the storage format via [migrations](https://en.wikipedia.org/wiki/Schema_migration) if needed.
Updating does not affect apps already installed on your iPhone/iPad.

## <a name="4-usage"></a> [4.](#4-usage) Using Appleseum after launch
This assumes you have already [installed Appleseum](#3-install), as well as [started the server component and opened the web interface](#2-modes).

> [!NOTE]
> Steps 1–4 can be done from any device (including the target one), while the installation itself in step 5 must be triggered on the target iPhone/iPad (by scanning the QR code with the camera or via Safari).

You can now continue:

1. On first use, you will probably need to sign in to an Apple account. In either local mode, you can skip this step if you plan to upload existing `.ipa` files to the library for installation. Enter a [two-factor authentication (2FA)](https://en.wikipedia.org/wiki/Multi-factor_authentication) code if prompted during sign-in;
2. Add the apps you need to the local library in one of the following ways:
   - **From [Appleseum Store](https://github.com/hyperion-cs/appleseum-store):** in "Available", select the apps you want and choose "Download";
   - **From the App Store catalog:** switch the catalog source to App Store (requires signing in to an Apple account; shows apps from the account's "purchase" history, including hidden ones), select the apps you want and choose "Download";
   - <a name="4-ipa-import"></a> **Manually:** upload `.ipa` files in "Downloads" (choose "More" => "Import .ipa" => "Choose files", or use [drag and drop](https://en.wikipedia.org/wiki/Drag_and_drop)).
3. In "Downloads", wait for the downloads to finish, then select the apps to install and choose "Start hosting";
4. In the "Prepare for hosting" window, select the target Apple account (the one signed in on your iPhone/iPad) and choose "Start hosting";
5. Start the installation on the target iPhone/iPad and confirm when the system prompts you:
   - **If you were already in Safari on the target iPhone/iPad:** simply tap "Install" in the corresponding window;
   - **If you did the preparation on another device:** scan the QR code in the hosting window with your iPhone/iPad camera. If no QR code is shown, open the Appleseum web interface in Safari on the target device and tap "Install" in "Hosting", or copy the link from the hosting window into the Safari address bar.
6. Wait for Appleseum to confirm that the [transfer is complete](#4-ipa-transfer), then go to the Home Screen and check that the apps are installed (if they are still installing, wait until they finish).

> [!NOTE]
> <a name="4-ipa-transfer"></a> Keep Appleseum's server component running until the `.ipa` files have finished transferring to the iPhone/iPad; progress is shown in the web interface. Ctrl+C in the terminal stops the utility.

## <a name="5-options"></a> [5.](#5-options) Launch options

| Name                    | Type          | Default                          | Description                                                                                                                                                                                                                                                                                                                              |
| ----------------------- | ------------- | -------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| <code>--http port&#124;ip:port</code>  | <code>int&#124;string</code> | `8080`                           | http listener for frontend, our [API](https://en.wikipedia.org/wiki/API) and `.ipa` files. If only a port is specified, the server listens on all network interfaces.                                                                                                                                                                                      |
| <code>--https port&#124;ip:port</code> | <code>int&#124;string</code> | `8443`; disabled with `--public` | https listener for [installation manifests](https://en.wikipedia.org/wiki/Manifest_file), using a [self-signed certificate](https://en.wikipedia.org/wiki/Self-signed_certificate). If only a port is specified, the server listens on all network interfaces. Cannot be specified with `--public`.                                                     |
| <code>--localhost-resolver auto&#124;bonjour&#124;nip</code> | `string` | `auto` | Hostname resolver for same-device installation in iSH.<br>`auto`: try the device's local [Bonjour](https://en.wikipedia.org/wiki/Bonjour_%28software%29) service, then fall back to `nip` (default).<br>`bonjour`: use only the device's local Bonjour service.<br>`nip`: resolve the local ip via nip.io.<br>Warning: `nip` uses third-party DNS outside this device and Apple; no http requests are sent to nip.io. |
| `--public`              | `bool`        | `false`                          | Use separate browser sessions. Disable the built-in https listener and serve everything on `--http`. Requires a reverse proxy with a valid https certificate for the entire utility. Cannot be combined with `--debug=web` or `--https`. See [section 2.2](#2.2-public-server). |
| `--shared-library`      | `bool`        | `false`                          | Share the local library among all users; otherwise, show only the current account’s apps. Requires `--public`. Other accounts’ apps remain read-only.                                                                                                                                                                                                                                     |
| `--url-prefix prefix`   | `string`      | —                                | URL path prefix when serving behind a reverse proxy (for example, `/appleseum`). Requires `--public`. The reverse proxy must forward requests with the prefix intact.                                                                                                                                                                                                                 |
| `--data path` | `string` | Windows: `%LOCALAPPDATA%\Appleseum\data`<br>macOS: `~/Library/Application Support/Appleseum`<br>Linux, Android (Termux), iOS/iPadOS (iSH): `~/.local/share/appleseum` | Runtime data directory. Linux, Android (Termux) and iOS/iPadOS (iSH) respect an absolute `XDG_DATA_HOME`. The selected absolute path is printed at startup. |
| `--settings`            | `bool`        | `false`                          | Enable the settings tab and its API.                                                                                                                                                                                                                                                                                         |
| `--idle-timeout duration` | `duration`  | `0` (disabled)                   | Automatically stop the server after the specified period of inactivity ([Go duration](https://pkg.go.dev/time#ParseDuration) format, e.g., `5m`, `30m`, `1h`). `0` disables the timeout. |
| <code>--debug[=web&#124;raw]</code>    | `string`      | —                                | `--debug` or `--debug=web`: enable the debug tab, http logs and internal errors. Web logs are stored in `logs/` inside the data directory. `--debug=raw`: write process, network and database diagnostics to `logs/debug.log` inside the data directory, without the debug tab. Only web mode is incompatible with `--public`. |
| `-h, --help`            | —             | —                                | Show this help and exit.                                                                                                                                                                                                                                                                                                                 |

## <a name="6-faq"></a> [6.](#6-faq) FAQ
#### <a name="6.1-public-server"></a> [6.1.](#6.1-public-server) Is there a public Appleseum server run by the authors?
No. In that case, you could not verify that the server was running the code from this repository without any modifications. You should also consider the limitations of [public mode](#2.2-public-server).

#### <a name="6.2-account-data"></a> [6.2.](#6.2-account-data) Could my Apple account be stolen?
No, as long as you follow the recommendations in this README. The original version uses your credentials only to communicate with Apple's servers and does not send them to the project's authors and/or unrelated services; you can check this in the [source code](https://github.com/hyperion-cs/appleseum). The authors devote substantial time to security, taking all necessary steps (within their capabilities) to prevent data leaks. Appleseum does not store passwords in plaintext. And in public mode, the decryption key is saved only in the browser on the user's device, i.e., not stored on the server.

#### <a name="6.3-verification-code"></a> [6.3.](#6.3-verification-code) Will I need to enter a 2FA code every time?
Usually, a code is needed only on the first sign-in. To Apple, Appleseum looks like a real device running macOS, and its device parameters are saved locally between launches.

#### <a name="6.4-catalog"></a> [6.4.](#6.4-catalog) Which apps are available in the catalog?
After you sign in to your Apple account, the catalog gives you access to every app you have ever obtained with that account, regardless of which device you installed it on. This includes apps delisted from the App Store; installing them is Appleseum's main purpose. Apple counts apps obtained for free as "purchases" too.

In addition to your App Store purchase history, you can switch the catalog to the curated [Appleseum Store](https://github.com/hyperion-cs/appleseum-store) — see its README for how to use it and [how to submit apps](https://github.com/hyperion-cs/appleseum-store#3.1-submit-app).

#### <a name="6.5-other-account-apps"></a> [6.5.](#6.5-other-account-apps) Can I install an app that is not in my Apple account's purchase history?
Yes. You can download it from [Appleseum Store](https://github.com/hyperion-cs/appleseum-store), download it in Appleseum using another account whose purchase history includes it, or [import an existing `.ipa` file](#4-ipa-import) (e.g., a portable `.ipa` from another user). You can collect apps from different accounts in the local library and install them even on an iPhone/iPad that has never had them before. There is no need to switch accounts on the iPhone/iPad or enter someone else's password there.

#### <a name="6.6-update-delisted-apps"></a> [6.6.](#6.6-update-delisted-apps) Can I update an app delisted from the App Store?
Yes, but for now you need to uninstall the old version before installing the new one, which may erase the app's local data. We are working on a way to update apps without uninstalling them.

#### <a name="6.7-sharing-ipa"></a> [6.7.](#6.7-sharing-ipa) Is it safe to share my `.ipa` files?
Yes, as long as the file is de-identified and unbound from an account. Fortunately, for new downloads, Appleseum strips personal and account-related data from `.ipa` [metadata](https://en.wikipedia.org/wiki/Metadata) on its own and removes the owner binding ([FairPlay](https://en.wikipedia.org/wiki/FairPlay) DRM — it fetches the corresponding key for the current account automatically). To share such a file safely, you can export it in "Portable" mode. You can also contribute such portable files to [Appleseum Store](https://github.com/hyperion-cs/appleseum-store#3.1-submit-app).

There can be caveats with manually imported `.ipa` files and downloads from older versions of Appleseum: if no DRM key is available for them, personal and account-related data may remain in the metadata. None of these details can be used to sign in to an Apple account or unlock a device, though they still expose some information about the owner. When the original account's DRM key is available, Appleseum automatically unbinds and cleans the `.ipa` on export, hosting or when you open its details (where you can also check the safety status of any app file).

#### <a name="6.8-compatibility"></a> [6.8.](#6.8-compatibility) Which iOS/iPadOS versions does Appleseum work with?
App installation through Appleseum has been successfully tested in [all modes](#2-modes) on Apple devices running the iOS/iPadOS versions listed below. App files must also be compatible with your device: they usually are, but there may be restrictions, e.g., based on the OS version.

| Device | Tested OS versions |
| ------ | ------------------ |
| iPhone | iOS 17.3.1, 26.5.2, 27.2.1 |
| iPad   | iPadOS 26.7.1      |

#### <a name="6.9-offline"></a> [6.9.](#6.9-offline) Can I use Appleseum without an internet connection or an Apple sign-in?
Yes, in either local mode. You can [import existing `.ipa` files](#4-ipa-import) or use files already in the library to install apps without an internet connection or signing in to Apple. For unbound (portable) `.ipa` files, the target account's DRM key is needed: if it is not yet in Appleseum, you need to fetch it once by signing in (which requires an internet connection) or add it manually.

#### <a name="6.10-distribution"></a> [6.10.](#6.10-distribution) How is Appleseum distributed?
Appleseum is written in pure [Go](https://en.wikipedia.org/wiki/Go_%28programming_language%29) and comes as a single lightweight, self-contained executable. Installation methods are described in [section 3](#3-install).

#### <a name="6.11-internals"></a> [6.11.](#6.11-internals) Where can I learn more about how Appleseum works internally?
- [Article on Habr](https://habr.com/ru/articles/1109020/) [[Gist mirror](https://gist.github.com/hyperion-cs/0e22b34837b834e43de1e99f92e7ad7a)]

#### <a name="6.12-build-from-source"></a> [6.12.](#6.12-build-from-source) How can I build Appleseum from source?
You can use the [release workflow](.github/workflows/release.yml) as a reference.

## <a name="7-similar-projects-and-references"></a> [7.](#7-similar-projects-and-references) Similar projects & references
- [majd/ipatool](https://github.com/majd/ipatool);
- [Lakr233/Asspp](https://github.com/Lakr233/Asspp);
- [DrWhax/unfairplay](https://github.com/DrWhax/unfairplay).

## <a name="8-third-party-dependencies"></a> [8.](#8-third-party-dependencies) Third-Party Dependencies
- [andybalholm/brotli](https://github.com/andybalholm/brotli);
- [klauspost/compress](https://github.com/klauspost/compress);
- [gofrs/flock](https://github.com/gofrs/flock);
- [howett.net/plist](https://pkg.go.dev/howett.net/plist);
- [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite);
- [refraction-networking/utls](https://github.com/refraction-networking/utls);
- [google/uuid](https://github.com/google/uuid);
- [skip2/go-qrcode](https://github.com/skip2/go-qrcode).

## <a name="9-contributing"></a> [9.](#9-contributing) Contributing
We would be happy if you could help us improve Appleseum by opening [issues](https://github.com/hyperion-cs/appleseum/issues) or submitting [pull requests](https://github.com/hyperion-cs/appleseum/pulls). You can also help expand the catalog of delisted apps in [Appleseum Store](https://github.com/hyperion-cs/appleseum-store#3.1-submit-app). You can also star the repository so you do not lose track of the project. The repository is available [here](https://github.com/hyperion-cs/appleseum).
