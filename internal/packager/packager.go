package packager

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"text/template"
	"time"
)

type Config struct {
	OS                  string
	WindowsISO          string
	DriversDir          string
	CloudbaseInitMSI    string
	OutputImage         string
	WorkDir             string
	DiskSize            string
	CPUs                int
	MemoryMB            int
	Headless            bool
	QemuSystemBin       string
	QemuImgBin          string
	SWTPMBin            string
	QemuAccel           string
	QemuCPU             string
	OVMFCode            string
	OVMFVarsTemplate    string
	WindowsEditionIndex int
	AdminPassword       string
	AdminUsername       string
	EnableRDP           bool
	LogWriter           io.Writer
	Interactive         bool
}

type buildContext struct {
	cfg             Config
	buildDir        string
	diskPath        string
	finalOutputPath string
	driverISORoot   string
	driverISOPath   string
	answerRoot      string
	answerISOPath   string
	ovmfVarsPath    string
	tpmDir          string
	tpmSock         string
	logWriter       io.Writer
	osProfile       osProfile
}

type osProfile struct {
	Name          string
	TemplatePath  string
	VirtioFlavor  string
	EnableTPM     bool
	DriverFolders []string
}

type templateData struct {
	AdminPassword       string
	WindowsEditionIndex int
	VirtioFlavor        string
	AdminUsername       string
	EnableRDP           bool
}

func Run(ctx context.Context, cfg Config) error {
	if cfg.AdminUsername == "" {
		cfg.AdminUsername = "Administrator"
	}
	if cfg.LogWriter == nil {
		cfg.LogWriter = os.Stdout
	}

	if err := validateConfig(cfg); err != nil {
		return err
	}

	profile, err := getOSProfile(cfg.OS)
	if err != nil {
		return err
	}

	stamp := time.Now().Format("20060102-150405")
	buildDir := filepath.Join(cfg.WorkDir, fmt.Sprintf("%s-%s", cfg.OS, stamp))

	bc := buildContext{
		cfg:             cfg,
		buildDir:        buildDir,
		diskPath:        filepath.Join(buildDir, "disk.raw.qcow2"),
		finalOutputPath: cfg.OutputImage,
		driverISORoot:   filepath.Join(buildDir, "driver-bundle"),
		driverISOPath:   filepath.Join(buildDir, "virtio-bundle.iso"),
		answerRoot:      filepath.Join(buildDir, "answer-media"),
		answerISOPath:   filepath.Join(buildDir, "answer.iso"),
		ovmfVarsPath:    filepath.Join(buildDir, "OVMF_VARS.fd"),
		tpmDir:          filepath.Join(buildDir, "swtpm"),
		tpmSock:         filepath.Join(buildDir, "swtpm", "swtpm-sock"),
		logWriter:       cfg.LogWriter,
		osProfile:       profile,
	}

	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		return fmt.Errorf("create build dir: %w", err)
	}

	if err := prepareDriverBundle(bc); err != nil {
		return err
	}
	if err := buildISO(ctx, bc.logWriter, bc.driverISORoot, bc.driverISOPath); err != nil {
		return fmt.Errorf("build driver ISO: %w", err)
	}

	if err := prepareAnswerMedia(bc); err != nil {
		return err
	}
	if err := buildISO(ctx, bc.logWriter, bc.answerRoot, bc.answerISOPath); err != nil {
		return fmt.Errorf("build answer ISO: %w", err)
	}

	if err := copyFile(cfg.OVMFVarsTemplate, bc.ovmfVarsPath); err != nil {
		return fmt.Errorf("prepare OVMF vars file: %w", err)
	}

	if err := runCmd(ctx, bc.logWriter, cfg.QemuImgBin, "create", "-f", "qcow2", "-o", "cluster_size=65536,lazy_refcounts=on,preallocation=metadata", bc.diskPath, cfg.DiskSize); err != nil {
		return fmt.Errorf("create qcow2: %w", err)
	}

	if err := runInstallVM(ctx, bc); err != nil {
		return err
	}

	if err := compactImage(ctx, bc); err != nil {
		return err
	}

	return nil
}

func validateConfig(cfg Config) error {
	for _, p := range []string{cfg.WindowsISO, cfg.DriversDir, cfg.OVMFCode, cfg.OVMFVarsTemplate} {
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("required path not found: %s", p)
		}
	}
	if cfg.CloudbaseInitMSI != "" {
		if _, err := os.Stat(cfg.CloudbaseInitMSI); err != nil {
			return fmt.Errorf("cloudbase-init msi path not found: %s", cfg.CloudbaseInitMSI)
		}
	}
	return nil
}

func getOSProfile(target string) (osProfile, error) {
	switch strings.ToLower(target) {
	case "win11", "windows11", "windows-11":
		return osProfile{
			Name:          "Windows 11",
			TemplatePath:  filepath.Join("templates", "autounattend.win11.xml.tmpl"),
			VirtioFlavor:  "w11",
			EnableTPM:     true,
			DriverFolders: []string{"viostor", "vioscsi", "NetKVM", "Balloon", "vioserial", "qemupciserial", "fwcfg", "viorng"},
		}, nil
	case "ws2025", "windows2025", "server2025", "windows-server-2025":
		return osProfile{
			Name:          "Windows Server 2025",
			TemplatePath:  filepath.Join("templates", "autounattend.ws2025.xml.tmpl"),
			VirtioFlavor:  "2k25",
			EnableTPM:     false,
			DriverFolders: []string{"viostor", "vioscsi", "NetKVM", "Balloon", "vioserial", "qemupciserial", "fwcfg", "viorng"},
		}, nil
	default:
		return osProfile{}, fmt.Errorf("unsupported os %q, use win11 or ws2025", target)
	}
}

func prepareDriverBundle(bc buildContext) error {
	if err := os.MkdirAll(bc.driverISORoot, 0o755); err != nil {
		return fmt.Errorf("create driver bundle root: %w", err)
	}

	for _, folder := range bc.osProfile.DriverFolders {
		src := filepath.Join(bc.cfg.DriversDir, folder, bc.osProfile.VirtioFlavor, "amd64")
		dst := filepath.Join(bc.driverISORoot, folder, bc.osProfile.VirtioFlavor, "amd64")
		if _, err := os.Stat(src); err != nil {
			return fmt.Errorf("missing driver folder: %s", src)
		}
		if err := copyDir(src, dst); err != nil {
			return fmt.Errorf("copy driver folder %s: %w", folder, err)
		}
	}

	guestAgent := filepath.Join(bc.cfg.DriversDir, "guest-agent", "qemu-ga-x86_64.msi")
	if _, err := os.Stat(guestAgent); err == nil {
		if err := copyFile(guestAgent, filepath.Join(bc.driverISORoot, "qemu-ga-x86_64.msi")); err != nil {
			return fmt.Errorf("copy qemu guest agent MSI: %w", err)
		}
	}

	if bc.cfg.CloudbaseInitMSI != "" {
		if err := copyFile(bc.cfg.CloudbaseInitMSI, filepath.Join(bc.driverISORoot, "CloudbaseInitSetup.msi")); err != nil {
			return fmt.Errorf("copy cloudbase-init MSI: %w", err)
		}
	}

	marker := filepath.Join(bc.driverISORoot, "PACKAGER.TAG")
	if err := os.WriteFile(marker, []byte("windows-packager\n"), 0o644); err != nil {
		return fmt.Errorf("write bundle marker: %w", err)
	}
	return nil
}

func prepareAnswerMedia(bc buildContext) error {
	if err := os.MkdirAll(filepath.Join(bc.answerRoot, "scripts"), 0o755); err != nil {
		return fmt.Errorf("create answer media scripts dir: %w", err)
	}

	tplBytes, err := os.ReadFile(bc.osProfile.TemplatePath)
	if err != nil {
		return fmt.Errorf("read template %s: %w", bc.osProfile.TemplatePath, err)
	}
	tpl, err := template.New("autounattend").Parse(string(tplBytes))
	if err != nil {
		return fmt.Errorf("parse template: %w", err)
	}

	data := templateData{
		AdminPassword:       bc.cfg.AdminPassword,
		WindowsEditionIndex: bc.cfg.WindowsEditionIndex,
		VirtioFlavor:        bc.osProfile.VirtioFlavor,
		AdminUsername:       bc.cfg.AdminUsername,
		EnableRDP:           bc.cfg.EnableRDP,
	}

	var rendered bytes.Buffer
	if err := tpl.Execute(&rendered, data); err != nil {
		return fmt.Errorf("render template: %w", err)
	}

	if err := os.WriteFile(filepath.Join(bc.answerRoot, "Autounattend.xml"), rendered.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write autounattend: %w", err)
	}

	if err := copyFile(filepath.Join("scripts", "PostInstall.ps1"), filepath.Join(bc.answerRoot, "scripts", "PostInstall.ps1")); err != nil {
		return fmt.Errorf("copy PostInstall.ps1: %w", err)
	}
	if err := copyFile(filepath.Join("scripts", "Sysprep-Unattend.xml"), filepath.Join(bc.answerRoot, "scripts", "Sysprep-Unattend.xml")); err != nil {
		return fmt.Errorf("copy sysprep unattend: %w", err)
	}

	return nil
}

func buildISO(ctx context.Context, out io.Writer, srcDir, outISO string) error {
	if runtime.GOOS != "darwin" {
		return errors.New("this implementation currently supports macOS only (requires hdiutil)")
	}
	if err := os.RemoveAll(outISO); err != nil {
		return fmt.Errorf("remove existing iso %s: %w", outISO, err)
	}
	return runCmd(ctx, out, "hdiutil", "makehybrid", "-iso", "-joliet", "-o", outISO, srcDir)
}

func runInstallVM(ctx context.Context, bc buildContext) error {
	accel, cpu := defaultQEMUCPUAndAccel()
	if bc.cfg.QemuAccel != "" {
		accel = bc.cfg.QemuAccel
	}
	if bc.cfg.QemuCPU != "" {
		cpu = bc.cfg.QemuCPU
	}

	if bc.osProfile.EnableTPM {
		if err := os.MkdirAll(bc.tpmDir, 0o755); err != nil {
			return fmt.Errorf("create swtpm dir: %w", err)
		}
	}

	var swtpmCmd *exec.Cmd
	if bc.osProfile.EnableTPM {
		swtpmArgs := []string{
			"socket",
			"--tpmstate", "dir=" + bc.tpmDir,
			"--ctrl", "type=unixio,path=" + bc.tpmSock,
			"--tpm2",
			"--log", "level=20",
		}
		swtpmCmd = exec.CommandContext(ctx, bc.cfg.SWTPMBin, swtpmArgs...)
		swtpmCmd.Stdout = bc.logWriter
		swtpmCmd.Stderr = bc.logWriter
		if err := swtpmCmd.Start(); err != nil {
			return fmt.Errorf("start swtpm: %w", err)
		}
		defer func() {
			if swtpmCmd.Process != nil {
				_ = swtpmCmd.Process.Kill()
				_, _ = swtpmCmd.Process.Wait()
			}
		}()

		for i := 0; i < 50; i++ {
			if _, err := os.Stat(bc.tpmSock); err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if _, err := os.Stat(bc.tpmSock); err != nil {
			return fmt.Errorf("swtpm socket not ready: %w", err)
		}
	}

	args := []string{
		"-machine", "q35,accel=" + accel,
		"-cpu", cpu,
		"-smp", fmt.Sprintf("%d", bc.cfg.CPUs),
		"-m", fmt.Sprintf("%d", bc.cfg.MemoryMB),
		"-boot", "order=d,menu=on",
		"-drive", fmt.Sprintf("if=pflash,format=raw,readonly=on,file=%s", bc.cfg.OVMFCode),
		"-drive", fmt.Sprintf("if=pflash,format=raw,file=%s", bc.ovmfVarsPath),
		"-drive", fmt.Sprintf("file=%s,if=virtio,format=qcow2,discard=unmap", bc.diskPath),
		"-drive", fmt.Sprintf("file=%s,media=cdrom,if=ide,index=0", bc.cfg.WindowsISO),
		"-drive", fmt.Sprintf("file=%s,media=cdrom,if=ide,index=1", bc.answerISOPath),
		"-drive", fmt.Sprintf("file=%s,media=cdrom,if=ide,index=2", bc.driverISOPath),
		"-device", "virtio-net-pci",
	}

	if bc.osProfile.EnableTPM {
		args = append(args,
			"-chardev", "socket,id=chrtpm,path="+bc.tpmSock,
			"-tpmdev", "emulator,id=tpm0,chardev=chrtpm",
			"-device", "tpm-tis,tpmdev=tpm0",
		)
	}

	if bc.cfg.Headless {
		args = append(args, "-nographic")
	}

	vmCmd := exec.CommandContext(ctx, bc.cfg.QemuSystemBin, args...)
	vmCmd.Stdout = bc.logWriter
	vmCmd.Stderr = bc.logWriter
	if bc.cfg.Interactive {
		vmCmd.Stdin = os.Stdin
	}

	if err := vmCmd.Run(); err != nil {
		return fmt.Errorf("qemu run failed: %w", err)
	}

	return nil
}

func defaultQEMUCPUAndAccel() (accel string, cpu string) {
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		return "tcg", "max"
	}
	return "hvf:tcg", "host"
}

func compactImage(ctx context.Context, bc buildContext) error {
	if err := os.MkdirAll(filepath.Dir(bc.finalOutputPath), 0o755); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}
	if err := runCmd(ctx, bc.logWriter, bc.cfg.QemuImgBin,
		"convert",
		"-O", "qcow2",
		"-c",
		"-o", "cluster_size=65536,lazy_refcounts=on",
		bc.diskPath,
		bc.finalOutputPath,
	); err != nil {
		return fmt.Errorf("compact image: %w", err)
	}
	return nil
}

func runCmd(ctx context.Context, out io.Writer, bin string, args ...string) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdout = out
	cmd.Stderr = out
	return cmd.Run()
}

func copyDir(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}
