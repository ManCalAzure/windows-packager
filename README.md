# windows-packager

`windows-packager` builds unattended Windows qcow2 images on macOS for x86_64 virtualization targets.

It supports:
- Windows 11
- Windows Server 2025

It automates:
- unattended installation from ISO
- VirtIO driver injection from local `drivers/`
- optional Cloudbase-Init install
- optional QEMU Guest Agent install
- optional RDP enablement
- Sysprep (`/generalize /oobe /shutdown /mode:vm`)
- qcow2 compression for smaller final artifacts

## Key behavior

- Host: macOS
- Guest architecture output: x86_64 qcow2
- Firmware: OVMF (UEFI)
- TPM:
  - Windows 11: enabled via `swtpm`
  - Windows Server 2025: not required by default in this app
- On Apple Silicon: defaults to QEMU `tcg` + `-cpu max` for x86_64 emulation
- On Intel Mac: defaults to `hvf:tcg` + `-cpu host`

## Project layout

- `cmd/windows-packager/main.go`: CLI/UI entrypoint
- `internal/packager/packager.go`: image build pipeline
- `internal/ui/server.go`: built-in web UI
- `templates/autounattend.win11.xml.tmpl`: Win11 answer template
- `templates/autounattend.ws2025.xml.tmpl`: WS2025 answer template
- `scripts/PostInstall.ps1`: guest post-install automation
- `scripts/Sysprep-Unattend.xml`: sysprep unattend settings

## Prerequisites

## Host software

Install these on macOS:
- `qemu-system-x86_64`
- `qemu-img`
- `swtpm` (required for Win11 builds)
- `hdiutil` (already included on macOS)
- OVMF firmware files (defaults used by app):
  - `/opt/homebrew/share/qemu/edk2-x86_64-code.fd`
  - `/opt/homebrew/share/qemu/edk2-x86_64-vars.fd`

Example Homebrew packages:
```bash
brew install qemu swtpm
```

## Workspace inputs

Expected in your working directory (or pass explicit paths):
- Windows ISO(s), for example:
  - `./Win11.iso`
  - `./WinServer2025.iso`
- VirtIO drivers root:
  - `./drivers`
- Cloudbase-Init MSI (optional):
  - prefer `CloudbaseInitSetup_x64.msi`

## Build the binary

```bash
GOCACHE=/tmp/go-build go build -o windows-packager ./cmd/windows-packager
```

## Quick start

## Web UI flow (recommended)

1. Start UI:
```bash
./windows-packager -ui -ui-listen 127.0.0.1:8080
```

2. Open:
- `http://127.0.0.1:8080`

3. Fill the form:
- OS (`win11` or `ws2025`)
- ISO path
- `drivers` path
- Cloudbase MSI path (`_x64`)
- output path
- admin username/password
- enable RDP (optional)
- CPU/memory/disk size

4. Submit build and monitor logs in job page.

## CLI flow

### Windows 11

```bash
./windows-packager \
  -os win11 \
  -win-iso ./Win11.iso \
  -drivers-dir ./drivers \
  -cloudbase-msi ./CloudbaseInitSetup_x64.msi \
  -output ./build/win11-golden.qcow2 \
  -edition-index 1 \
  -admin-username Administrator \
  -admin-password 'ChangeMe123!' \
  -enable-rdp
```

### Windows Server 2025

```bash
./windows-packager \
  -os ws2025 \
  -win-iso ./WinServer2025.iso \
  -drivers-dir ./drivers \
  -cloudbase-msi ./CloudbaseInitSetup_x64.msi \
  -output ./build/ws2025-golden.qcow2 \
  -edition-index 1 \
  -admin-username Administrator \
  -admin-password 'ChangeMe123!'
```

## End-to-end build pipeline

For each run, the app:
1. Creates a timestamped working folder under `-workdir`.
2. Copies a minimal driver subset from `drivers/` into a generated driver ISO.
3. Renders OS-specific `Autounattend.xml` into answer ISO.
4. Creates qcow2 base disk.
5. Boots QEMU with OVMF and required media.
6. Unattended install runs and first logon executes `PostInstall.ps1`.
7. PostInstall installs drivers/agents, optional RDP, runs cleanup, runs sysprep, shuts down.
8. App compresses qcow2 to final `-output` file.

## CLI flags reference

Run `./windows-packager -h` for the live source of truth.

Main flags:
- `-os`: `win11` or `ws2025`
- `-win-iso`: Windows installer ISO path (required in CLI mode)
- `-drivers-dir`: VirtIO drivers root (default `./drivers`)
- `-cloudbase-msi`: Cloudbase-Init MSI path (optional)
- `-output`: final qcow2 path
- `-workdir`: build temp/work directory (default `./build`)
- `-edition-index`: Windows image index in install.wim/esd
- `-admin-username`: local admin user name metadata for post-install
- `-admin-password`: admin password used for unattended setup
- `-enable-rdp`: enable Remote Desktop and firewall rule in post-install
- `-disk-size`: initial qcow2 size (default `40G`)
- `-cpus`: vCPU count
- `-memory`: RAM in MB
- `-headless`: run QEMU without graphical display

QEMU/firmware overrides:
- `-qemu-system`
- `-qemu-img`
- `-swtpm`
- `-qemu-accel`
- `-qemu-cpu`
- `-ovmf-code`
- `-ovmf-vars`

UI flags:
- `-ui`
- `-ui-listen`

## UI field reference

- `Target OS`: chooses unattend template and TPM behavior.
- `Windows ISO Path`: installer ISO.
- `Drivers Directory`: VirtIO extracted driver tree.
- `Cloudbase-Init MSI`: optional MSI copied into driver media.
- `Output Image`: final compressed qcow2 output path.
- `Work Directory`: per-job temp output location.
- `Edition Index`: index used in `<InstallFrom><MetaData>`.
- `Disk Size`: created qcow2 virtual size.
- `vCPUs` / `Memory MB`: guest resources.
- `Admin Username` / `Admin Password`: post-install user/password settings.
- `Enable RDP`: configures terminal services + firewall for RDP.
- `Headless`: runs with no graphical window.
- `QEMU/OVMF fields`: binary and firmware path overrides.

## Notes on users and passwords

- `Admin Password` is set in unattended setup for built-in Administrator.
- If `Admin Username` is not `Administrator`, post-install creates that local user and adds it to Administrators.
- Use strong passwords for production images.

## Notes on Cloudbase-Init

- Use `CloudbaseInitSetup_x64.msi` for x86_64 Windows images.
- `CloudbaseInitSetup_x86.msi` is for 32-bit guests and should not be used here.

## Troubleshooting

## Build fails with missing files

Check paths passed to:
- `-win-iso`
- `-drivers-dir`
- `-cloudbase-msi` (if set)
- `-ovmf-code`
- `-ovmf-vars`

## Win11 install complains about TPM/Secure Boot

- Ensure `swtpm` is installed and callable as `swtpm` or pass `-swtpm` path.
- Ensure OVMF firmware paths are valid.

## Build is very slow on Apple Silicon

Expected: x86_64 guests use emulation (`tcg`).
To tune:
- reduce vCPUs if host contention appears
- reduce memory if host is swapping
- keep `-headless` enabled for CI/background runs

## No RDP access

- Ensure `-enable-rdp` was set.
- Verify network path/security groups in your target environment.
- Confirm guest IP and routing.

## Bigger qcow2 than expected

- Ensure Sysprep completed and VM shutdown occurred from sysprep.
- Check post-install logs for DISM cleanup/sysprep failures.
- Remember installed updates/features increase baseline size.

## Security and ops guidance

- Rotate default passwords immediately after first boot in target environment.
- Treat image build logs as sensitive if they include credentials.
- Keep Cloudbase-Init and VirtIO versions current.

## Example: run UI on a different port

```bash
./windows-packager -ui -ui-listen 127.0.0.1:9090
```

## Example: explicit binaries and firmware

```bash
./windows-packager \
  -os win11 \
  -win-iso ./Win11.iso \
  -drivers-dir ./drivers \
  -cloudbase-msi ./CloudbaseInitSetup_x64.msi \
  -output ./build/win11-custom.qcow2 \
  -qemu-system /opt/homebrew/bin/qemu-system-x86_64 \
  -qemu-img /opt/homebrew/bin/qemu-img \
  -swtpm /opt/homebrew/bin/swtpm \
  -ovmf-code /opt/homebrew/share/qemu/edk2-x86_64-code.fd \
  -ovmf-vars /opt/homebrew/share/qemu/edk2-x86_64-vars.fd
```
