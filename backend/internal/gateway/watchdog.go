package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type FileRestore struct {
	Mode         uint32 `json:"mode,omitempty"`
	InPlace      bool   `json:"in_place,omitempty"`
	ExpectedHash string `json:"expected_hash"`
	OldHash      string `json:"old_hash"`
	Target       string `json:"target"`
	Backup       string `json:"backup"`
	Existed      bool   `json:"existed"`
}
type rollbackSpec struct {
	WGProtectionRename *wgProtectionRename `json:"wireguard_protection_rename,omitempty"`
	ID                 string              `json:"id"`
	Kind               string              `json:"kind"`
	Summary            string              `json:"summary"`
	Created            float64             `json:"created"`
	Expires            float64             `json:"expires"`
	Status             string              `json:"status"`
	Undo               []Step              `json:"undo"`
	File               *FileRestore        `json:"file,omitempty"`
	Persist            M                   `json:"persist,omitempty"`
	Files              []*FileRestore      `json:"files,omitempty"`
	BeforeFile         []Step              `json:"before_file,omitempty"`
	AfterFile          []Step              `json:"after_file,omitempty"`
}

func (n *Network) specPath(p *NetworkPlan) string {
	return filepath.Join(n.app.base, "private", "network-plans", p.ID+".json")
}
func (n *Network) writeSpec(p *NetworkPlan, done int) error {
	end := min(done, len(p.undo))
	if len(p.undoEnds) == len(p.steps) && len(p.undoEnds) > 0 {
		end = 0
		if done > 0 {
			end = p.undoEnds[min(done, len(p.undoEnds))-1]
		}
	}
	undo := p.undo[:end]
	if len(p.undoStates) == len(p.steps) && done > 0 {
		undo = p.undoStates[min(done, len(p.steps))-1]
	}
	return writeJSON(n.specPath(p), rollbackSpec{ID: p.ID, Kind: p.Kind, Summary: p.Summary, Created: p.Created, Expires: p.Expires, Status: p.Status, Undo: undo, File: p.restoreFile, Files: p.restoreFiles, BeforeFile: p.beforeRestore, AfterFile: p.afterRestore, Persist: p.persist, WGProtectionRename: p.wgProtectionRename})
}
func (n *Network) arm(p *NetworkPlan) error {
	p.Expires = now() + 120
	p.Status = "armed"
	if e := n.writeSpec(p, 0); e != nil {
		return e
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	_, e = n.app.command(8, "", "systemd-run", "--quiet", "--unit=foxray-net-rollback-"+p.ID, "--on-active=120s", "--timer-property=AccuracySec=1s", "--property=UMask=0077", exe, "--rollback-plan", n.specPath(p))
	if e != nil {
		p.Status = "failed"
		_ = n.writeSpec(p, 0)
		return errors.New("无法创建独立回退定时器，未修改网络")
	}
	return nil
}
func (n *Network) refreshPlan(p *NetworkPlan) {
	var spec rollbackSpec
	if readJSON(n.specPath(p), &spec) == nil {
		p.Status = spec.Status
		p.Expires = spec.Expires
	}
}
func (n *Network) recoverPlans() {
	paths, _ := filepath.Glob(filepath.Join(n.app.base, "private", "network-plans", "*.json"))
	for _, path := range paths {
		var s rollbackSpec
		if readJSON(path, &s) != nil || !regexpID(s.ID) {
			continue
		}
		n.plans[s.ID] = &NetworkPlan{ID: s.ID, Kind: s.Kind, Summary: s.Summary, Created: s.Created, Expires: s.Expires, Status: s.Status, Warnings: []string{}, Preview: []string{}, undo: s.Undo, restoreFile: s.File, persist: s.Persist, wgProtectionRename: s.WGProtectionRename}
	}
}
func RollbackFile(path string) error { return rollbackFile(path, SystemRunner{}) }
func rollbackFile(path string, runner Runner) error {
	if !strings.HasSuffix(path, ".json") || filepath.Base(filepath.Dir(path)) != "network-plans" {
		return errors.New("回退计划路径无效")
	}
	stat, e := os.Lstat(path)
	if e != nil || !stat.Mode().IsRegular() || !securePlan(stat) {
		return errors.New("回退计划权限无效")
	}
	unlock, e := lockPlan(path + ".lock")
	if e != nil {
		return e
	}
	defer unlock()
	var spec rollbackSpec
	if e = readJSON(path, &spec); e != nil {
		return e
	}
	if spec.Status == "confirmed" || spec.Status == "rolled_back" || spec.Status == "failed" {
		return nil
	}
	if spec.Kind == "warp-host" {
		base := filepath.Dir(filepath.Dir(filepath.Dir(path)))
		if regular(filepath.Join(base, "private", "dns-worker.enabled")) {
			defer func() {
				_, _ = dnsCall(context.Background(), base, false, dnsMessage{Action: "refresh"}, 10*time.Second)
			}()
		}
		unlockPolicy, err := lockWarpPolicyFile(base)
		if err != nil {
			return err
		}
		defer unlockPolicy()
	}
	files := append([]*FileRestore(nil), spec.Files...)
	if spec.File != nil {
		files = append(files, spec.File)
	}
	fail := func(err error) error { spec.Status = "rollback_error"; _ = writeJSON(path, spec); return err }
	for _, f := range files {
		if f == nil || (filepath.Dir(f.Target) != "/etc/wireguard" && !(spec.Kind == "dns" && dnsmasqManagedPath(f.Target)) && !((f.Target == "/etc/netns/foxray-warp/resolv.conf" || f.Target == "/etc/foxray/warp-netns-resolv.conf") && f.InPlace)) {
			return fail(errors.New("回退文件不在受管接口目录"))
		}
		if _, err := managedFileNeedsRestore(f); err != nil {
			return fail(err)
		}
	}
	if spec.Kind == "wireguard" && len(files) > 0 {
		changed := false
		for _, file := range files {
			if file.ExpectedHash != "" {
				changed = true
			}
		}
		if !changed {
			spec.BeforeFile = nil
			spec.AfterFile = nil
		}
	}
	if err := prepareWGRollbackFiles(path, &spec, files); err != nil {
		return fail(err)
	}
	for _, step := range spec.BeforeFile {
		if err := runRollbackStep(runner, step); err != nil {
			return fail(err)
		}
	}
	for _, f := range files {
		if err := restoreManagedFile(f); err != nil {
			return fail(err)
		}
	}
	failed := false
	for i := len(spec.Undo) - 1; i >= 0; i-- {
		if runRollbackStep(runner, spec.Undo[i]) != nil {
			failed = true
		}
	}
	for _, step := range spec.AfterFile {
		if runRollbackStep(runner, step) != nil {
			failed = true
		}
	}
	if failed {
		spec.Status = "rollback_error"
	} else {
		spec.Status = "rolled_back"
	}
	if e = writeJSON(path, spec); e != nil {
		return e
	}
	if failed {
		return errors.New("部分回退命令未完成，请查看当前接口与规则")
	}
	return nil
}
func (n *Network) confirmSpec(p *NetworkPlan) error {
	path := n.specPath(p)
	unlock, e := lockPlan(path + ".lock")
	if e != nil {
		return e
	}
	defer unlock()
	var spec rollbackSpec
	if readJSON(path, &spec) != nil {
		return errors.New("回退计划无法读取")
	}
	if spec.Status != "awaiting_confirmation" || spec.Expires-now() < 5 {
		return errors.New("确认期限已到或即将到，请等待回退后重新应用")
	}
	spec.Status = "confirmed"
	if e = writeJSON(path, spec); e != nil {
		return e
	}
	p.Status = "confirmed"
	return nil
}

var _ json.RawMessage

func managedFileNeedsRestore(f *FileRestore) (bool, error) {
	if f.ExpectedHash == "" {
		return false, nil
	}
	current, e := os.ReadFile(f.Target)
	missing := os.IsNotExist(e)
	if e != nil && !missing {
		return false, errors.New("回退无法检查接口配置")
	}
	if missing && !f.Existed {
		return false, nil
	}
	if !missing && fingerprint(string(current)) == f.OldHash {
		return false, nil
	}
	if f.ExpectedHash == "delete" {
		if !missing {
			return false, errors.New("配置在应用后被其他操作修改，未覆盖")
		}
	} else if missing || fingerprint(string(current)) != f.ExpectedHash {
		return false, errors.New("接口配置与本次写入不匹配，未覆盖其他修改")
	}
	if f.Existed {
		old, err := os.ReadFile(f.Backup)
		if err != nil || fingerprint(string(old)) != f.OldHash {
			return false, errors.New("原配置备份不可用")
		}
	}
	return true, nil
}
func restoreManagedFile(f *FileRestore) error {
	needed, err := managedFileNeedsRestore(f)
	if err != nil || !needed {
		return err
	}

	if f.Existed {
		old, e := os.ReadFile(f.Backup)
		if e != nil || fingerprint(string(old)) != f.OldHash {
			return errors.New("原配置备份不可用")
		}
		if f.InPlace {
			return os.WriteFile(f.Target, old, 0644)
		}
		mode := os.FileMode(f.Mode & 0777)
		if mode == 0 {
			mode = 0600
		}
		return atomicFile(f.Target, old, mode)
	}
	return os.Remove(f.Target)
}

func runRollbackStep(runner Runner, step Step) error {
	if len(step.Args) == 0 {
		return errors.New("回退命令无效")
	}
	switch step.Args[0] {
	case "sysctl":
		if len(step.Args) != 3 || step.Args[1] != "-qw" || step.Args[2] != "net.ipv4.ip_forward=0" {
			return errors.New("回退 sysctl 不在允许列表")
		}
	case "ip", "systemctl", "firewall-cmd", "nft", "iptables", "ip6tables", "nmcli":
	default:
		exe, err := os.Executable()
		if err != nil || step.Args[0] != exe || len(step.Args) != 5 || step.Args[1] != "--wireguard-peer" || !wgKey(step.Args[2]) || step.Args[3] != "--interface" || iface(step.Args[4]) != nil {
			return errors.New("回退命令不在允许列表")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := runner.Run(ctx, step.Args, step.Input)
	return err
}
