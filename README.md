# Gost-ip6 — Latest Stable GOST

[فارسی](README-Fa.md)

An interactive Linux/systemd tunnel manager written in Go. The official [go-gost/gost](https://github.com/go-gost/gost) release is downloaded when installing or upgrading GOST; no GOST binary is bundled.

## Installation

As root on Linux with systemd (Ubuntu/Debian recommended; curl, sha256sum and CA certificates required):

    bash <(curl -fsSL https://raw.githubusercontent.com/AD2L7ER/Gost-ip6/main/install.sh)

The first run installs the manager. Later runs of the same command open the installed menu directly when its version matches the installer. Reopen the menu locally:

    gost-ip6

Use option 4 to update the manager, or force an update from the command line:

    bash <(curl -fsSL https://raw.githubusercontent.com/AD2L7ER/Gost-ip6/main/install.sh) --update

Check the manager version with `gost-ip6 --version`. Option 3 shows the installed GOST version and tunnel status.

Choose 1 or 2 to create a tunnel (installs GOST if missing), or 6 to install/update GOST without creating a tunnel. The installer uses GitHub's latest-release API, rejects drafts, prereleases and incompatible major versions, selects an exact Linux architecture archive, verifies SHA-256 and checks the executable version. The release version is not hardcoded.

## Menu

1. IPv4 tunnel
2. IPv6 tunnel
3. Status and installed versions
4. Update manager
5. Add another destination
6. Install/update latest stable GOST v3
7. Schedule managed tunnel restart
8. Schedule Linux cache clearing (optional; system-wide)
9. Enable BBR if supported by the current kernel
10. Uninstall manager and its own tunnel services
11. Exit

Enter comma-separated ports or an inclusive start,end range (1–65535). Incoming and destination ports are identical. Supports TCP, UDP and GOST gRPC transport. Choose the destination IP family and local listening address separately. TCP and gRPC share TCP listening ports. gRPC requires a compatible GOST client and is experimental upstream; for ordinary forwarding choose TCP. See [GOST documentation](https://gost.run/en/).

## Existing installations

Managed tunnels use /usr/local/lib/gost-ip6/gost, /etc/gost-ip6 and gost-ip6-tunnel-*.service. Existing /usr/local/bin/gost and legacy gost_*.service units are not overwritten by default. Do not create a new listener on an occupied port.

Option 6, sub-option 2 explicitly upgrades an existing regular GOST v3 executable at /usr/local/bin/gost when matching legacy services are found. Active matching units are restarted. A backup is retained and a failed restart triggers rollback. Review all dependencies on that binary before upgrading. GOST v2 migration is not automatic. Scheduled restarts and uninstall affect managed tunnels only. Uninstall does not undo a legacy binary upgrade or BBR.

## Operational notes

- Confirm public listeners only when appropriate and restrict access with your firewall; the manager does not modify firewall rules.
- Services start at boot and restart on failure. Very large port ranges require sufficient memory and file descriptors; test a small range first.
- BBR changes system-wide TCP settings; unsupported kernels are rejected.
- A restart can interrupt connections. Cache clearing is generally unnecessary and affects the entire system.
- Backups of replaced binaries are kept under /usr/local/lib/gost-ip6.
- Service status does not prove end-to-end connectivity. Test on a spare server before production use.

## Development

The Go manager uses only the standard library. The Bash bootstrap downloads a precompiled manager for the server architecture from the versioned Release named in the installer, verifies its SHA-256 checksum and checks the manager version before installation. It does not install packages or a Go compiler. To build locally instead, install Go 1.18+ and pass --build-from-source to the installer. Manager releases are built by GitHub Actions; update VERSION, managerVersion in main.go and manager_version in install.sh together when publishing a new release. Manager releases and upstream GOST versions are independent.

    bash -n install.sh && bash -n Gost.sh
    go vet ./...
    go test -v ./...
    go build -o gost-ip6 .

Optional upstream release verification:

    GOST_INTEGRATION=1 go test -v -run '^TestOfficialRelease$'

GOST is developed by the maintainers of [go-gost/gost](https://github.com/go-gost/gost).
