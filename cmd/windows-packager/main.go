package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"windows-packager/internal/packager"
	"windows-packager/internal/ui"
)

func main() {
	var cfg packager.Config
	var uiMode bool
	var uiListen string

	flag.StringVar(&cfg.OS, "os", "win11", "Target OS: win11 or ws2025")
	flag.StringVar(&cfg.WindowsISO, "win-iso", "", "Path to Windows ISO")
	flag.StringVar(&cfg.DriversDir, "drivers-dir", "./drivers", "Path to extracted virtio drivers directory")
	flag.StringVar(&cfg.CloudbaseInitMSI, "cloudbase-msi", "", "Path to Cloudbase-Init MSI (optional)")
	flag.StringVar(&cfg.OutputImage, "output", "", "Output qcow2 path (default: ./build/<os>.qcow2)")
	flag.StringVar(&cfg.WorkDir, "workdir", "./build", "Working directory")

	flag.StringVar(&cfg.DiskSize, "disk-size", "40G", "Initial qcow2 size")
	flag.IntVar(&cfg.CPUs, "cpus", 4, "vCPU count")
	flag.IntVar(&cfg.MemoryMB, "memory", 8192, "Memory in MB")
	flag.BoolVar(&cfg.Headless, "headless", false, "Run QEMU without graphical display")

	flag.StringVar(&cfg.QemuSystemBin, "qemu-system", "qemu-system-x86_64", "Path to qemu-system-x86_64 binary")
	flag.StringVar(&cfg.QemuImgBin, "qemu-img", "qemu-img", "Path to qemu-img binary")
	flag.StringVar(&cfg.SWTPMBin, "swtpm", "swtpm", "Path to swtpm binary")
	flag.StringVar(&cfg.QemuAccel, "qemu-accel", "", "QEMU accelerator override (auto if empty)")
	flag.StringVar(&cfg.QemuCPU, "qemu-cpu", "", "QEMU CPU model override (auto if empty)")
	flag.StringVar(&cfg.OVMFCode, "ovmf-code", "/opt/homebrew/share/qemu/edk2-x86_64-code.fd", "Path to OVMF code fd")
	flag.StringVar(&cfg.OVMFVarsTemplate, "ovmf-vars", "/opt/homebrew/share/qemu/edk2-x86_64-vars.fd", "Path to OVMF vars template fd")

	flag.IntVar(&cfg.WindowsEditionIndex, "edition-index", 1, "Windows image index inside install.wim/esd")
	flag.StringVar(&cfg.AdminUsername, "admin-username", "Administrator", "Local admin username")
	flag.StringVar(&cfg.AdminPassword, "admin-password", "P@ssw0rd!", "Administrator password for unattended install")
	flag.BoolVar(&cfg.EnableRDP, "enable-rdp", false, "Enable Remote Desktop in post-install")
	flag.BoolVar(&uiMode, "ui", false, "Run built-in web UI")
	flag.StringVar(&uiListen, "ui-listen", "127.0.0.1:8080", "Web UI listen address")
	flag.Parse()

	if uiMode {
		if err := ui.Run(uiListen); err != nil {
			log.Fatal(err)
		}
		return
	}

	if cfg.WindowsISO == "" {
		log.Fatal("-win-iso is required")
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if cfg.OutputImage == "" {
		cfg.OutputImage = filepath.Join(cfg.WorkDir, fmt.Sprintf("%s.qcow2", cfg.OS))
	}
	cfg.Interactive = true

	if err := packager.Run(ctx, cfg); err != nil {
		log.Fatal(err)
	}
}
