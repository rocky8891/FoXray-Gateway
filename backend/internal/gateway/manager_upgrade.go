package gateway

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func (a *App) ConfigureListener(address string) { a.listener = address }
func trustedManagerAsset(address, tag string) bool {
	return strings.HasPrefix(address, "https://github.com/rocky8891/FoXray-Gateway/releases/download/"+tag+"/")
}
func verifyManagerArchive(raw []byte, version string) (map[string][]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, errors.New("发行包不是有效ZIP")
	}
	if len(z.File) > 3000 {
		return nil, errors.New("发行包文件数量超过限制")
	}
	entries := map[string][]byte{}
	var total int64
	for _, f := range z.File {
		name := f.Name
		if strings.Contains(name, "\\") || strings.Contains(name, ":") || strings.HasPrefix(name, "/") || filepath.ToSlash(filepath.Clean(name)) != name || name == ".." || strings.HasPrefix(name, "../") || f.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("发行包包含不安全路径")
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if _, exists := entries[name]; exists {
			return nil, errors.New("发行包路径重复")
		}
		total += int64(f.UncompressedSize64)
		if total > 256*1024*1024 || f.UncompressedSize64 > 100*1024*1024 {
			return nil, errors.New("发行包解压大小超过限制")
		}
		r, e := f.Open()
		if e != nil {
			return nil, e
		}
		data, e := limitedRead(r, 100*1024*1024)
		_ = r.Close()
		if e != nil {
			return nil, e
		}
		entries[name] = data
	}
	manifest := map[string]string{}
	if json.Unmarshal(entries["MANIFEST_SHA256.json"], &manifest) != nil {
		return nil, errors.New("发行包缺少有效校验清单")
	}
	for name, data := range entries {
		if name == "MANIFEST_SHA256.json" {
			continue
		}
		hash := sha256.Sum256(data)
		if manifest[name] != hex.EncodeToString(hash[:]) {
			return nil, errors.New("发行包文件校验失败")
		}
	}
	for name := range manifest {
		if _, exists := entries[name]; !exists {
			return nil, errors.New("发行包校验清单引用缺失文件")
		}
	}
	binary := entries["foxray_v"+version]
	if len(binary) < 4 || !bytes.Equal(binary[:4], []byte{0x7f, 'E', 'L', 'F'}) || len(entries["web/index.html"]) == 0 {
		return nil, errors.New("发行包缺少Linux程序或前端入口")
	}
	return entries, nil
}
func insideBase(base, path string) bool {
	root, err := filepath.Abs(base)
	if err != nil {
		return false
	}
	target, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(root, target)
	return err == nil && relative != "." && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) && !filepath.IsAbs(relative)
}
func atomicLink(target, path string) error {
	temp := path + ".update-link"
	_ = os.Remove(temp)
	if err := os.Symlink(target, temp); err != nil {
		return err
	}
	return os.Rename(temp, path)
}
func (a *App) prepareManagerUpgrade(ctx context.Context, j *Job, expected string) error {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return errors.New("一键更新当前仅支持Linux amd64")
	}
	a.mutate.Lock()
	defer a.mutate.Unlock()
	pending := M{}
	if readJSON(filepath.Join(a.base, "private", "manager-upgrade-plan.json"), &pending) == nil && now()-num(pending["created_at"]) < 600 {
		return errors.New("已有管理服务更新计划，请等待完成")
	}
	if a.listener == "" {
		return errors.New("未配置管理服务健康检查地址")
	}
	release, err := a.githubRelease(ctx, "foxray")
	if err != nil {
		return err
	}
	tag := str(release["tag_name"])
	version := strings.TrimPrefix(tag, "v")
	if tag != expected {
		return errors.New("目标版本已变化，请重新检查并确认")
	}
	if !newerVersion(version, Version) {
		return errors.New("当前没有较新的稳定版本")
	}
	var asset M
	for _, value := range arr(release["assets"]) {
		row := obj(value)
		if str(row["name"]) == "FoXray-Gateway-"+tag+"-linux-amd64.zip" {
			asset = row
		}
	}
	digest := strings.TrimPrefix(str(asset["digest"]), "sha256:")
	expectedHash, err := hex.DecodeString(digest)
	address := str(asset["browser_download_url"])
	if err != nil || len(expectedHash) != 32 || !strings.HasPrefix(str(asset["digest"]), "sha256:") || !trustedManagerAsset(address, tag) {
		return errors.New("发行资产缺少可信SHA256或下载地址，未更新")
	}
	a.stage(j, "下载并校验 FoXray "+tag)
	req, _ := http.NewRequestWithContext(ctx, "GET", address, nil)
	response, err := a.httpClient().Do(req)
	if err != nil {
		return errors.New("发行包下载未完成")
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return errors.New("发行包下载响应异常")
	}
	raw, err := limitedRead(response.Body, 64*1024*1024)
	if err != nil {
		return err
	}
	hash := sha256.Sum256(raw)
	if !bytes.Equal(hash[:], expectedHash) {
		return errors.New("发行包SHA256与版本源不一致")
	}
	files, err := verifyManagerArchive(raw, version)
	if err != nil {
		return err
	}
	oldBin, err := filepath.EvalSymlinks(filepath.Join(a.base, "foxray"))
	if err != nil {
		return errors.New("当前程序入口不可读取")
	}
	oldWeb, err := filepath.EvalSymlinks(filepath.Join(a.base, "web"))
	if err != nil {
		return errors.New("当前前端入口不可读取")
	}
	if _, err = os.Readlink(filepath.Join(a.base, "foxray")); err != nil {
		return errors.New("当前安装未使用版本入口，请使用部署包升级")
	}
	if _, err = os.Readlink(filepath.Join(a.base, "web")); err != nil {
		return errors.New("当前前端未使用版本入口，请使用部署包升级")
	}
	root := filepath.Join(a.base, "releases")
	if err = os.MkdirAll(root, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(root, "v"+version+"-")
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(stage)
		}
	}()
	for name, data := range files {
		if name != "foxray_v"+version && !strings.HasPrefix(name, "web/") {
			continue
		}
		target := filepath.Join(stage, filepath.FromSlash(name))
		mode := os.FileMode(0644)
		if name == "foxray_v"+version {
			mode = 0755
		}
		if err = atomicFile(target, data, mode); err != nil {
			return err
		}
	}
	bin := filepath.Join(stage, "foxray_v"+version)
	web := filepath.Join(stage, "web")
	host, port, err := net.SplitHostPort(a.listener)
	if err != nil {
		return errors.New("健康检查监听地址无效")
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	checks := M{}
	for name, data := range files {
		if name == "foxray_v"+version || strings.HasPrefix(name, "web/") {
			checks[name] = hex.EncodeToString(sha256sum(data))
		}
	}
	plan := M{"file_sha256": checks, "version": version, "binary": bin, "web": web, "previous_binary": oldBin, "previous_web": oldWeb, "health": "http://" + net.JoinHostPort(host, port) + "/api/health", "created_at": now(), "binary_sha256": hex.EncodeToString(sha256sum(files["foxray_v"+version]))}
	plan["capture_record"] = filepath.Join(a.base, "private", "capture-manager-upgrade.json")
	plan["previous_version"] = Version
	plan["dns_worker"] = a.dnsControl != nil
	planPath := filepath.Join(a.base, "private", "manager-upgrade-plan.json")
	if err = writeJSON(planPath, plan); err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return err
	}
	if _, err = a.command(10, "", "systemd-run", "--quiet", "--collect", "--unit=foxray-version-upgrade", "--on-active=3s", "--timer-property=AccuracySec=1s", "--property=Type=oneshot", executable, "--apply-manager-update", "--base", a.base); err != nil {
		_ = os.Remove(planPath)
		return errors.New("未能安排独立更新进程，旧版本保持运行")
	}
	keep = true
	a.stage(j, "发行包校验通过；3秒后更新管理服务，页面将短暂重连")
	return nil
}
func sha256sum(data []byte) []byte { v := sha256.Sum256(data); return v[:] }
func managerHealth(address, version string) bool {
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("健康检查不接受重定向") }}
	defer client.CloseIdleConnections()
	response, err := client.Get(address)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 4*1024*1024))
	if err != nil {
		return false
	}
	var state M
	return json.Unmarshal(raw, &state) == nil && yes(state["ok"]) && str(state["version"]) == version
}
func applyManagerPlan(base string, plan M, runner Runner, healthy func(string, string) bool) error {
	for _, key := range []string{"binary", "web", "previous_binary", "previous_web"} {
		if !insideBase(base, str(plan[key])) {
			return errors.New("更新目标不在应用目录内")
		}
	}
	version := str(plan["version"])
	if !releaseVersion.MatchString(version) {
		return errors.New("目标版本无效")
	}
	raw, err := os.ReadFile(str(plan["binary"]))
	if err != nil || hex.EncodeToString(sha256sum(raw)) != str(plan["binary_sha256"]) {
		return errors.New("暂存程序校验失败")
	}
	checks := obj(plan["file_sha256"])
	if len(checks) == 0 {
		return errors.New("更新计划缺少文件校验")
	}
	stage := filepath.Dir(str(plan["binary"]))
	for name, expected := range checks {
		if name != "foxray_v"+version && !strings.HasPrefix(name, "web/") {
			return errors.New("更新计划包含无效文件")
		}
		target := filepath.Join(stage, filepath.FromSlash(name))
		if !insideBase(stage, target) {
			return errors.New("更新文件越界")
		}
		data, err := os.ReadFile(target)
		if err != nil || hex.EncodeToString(sha256sum(data)) != str(expected) {
			return errors.New("暂存文件校验失败")
		}
	}
	if checks["web/index.html"] == nil {
		return errors.New("更新计划缺少前端入口校验")
	}
	if filepath.Clean(str(plan["web"])) != filepath.Join(stage, "web") || filepath.Base(str(plan["binary"])) != "foxray_v"+version {
		return errors.New("暂存版本结构无效")
	}
	currentBin, err := filepath.EvalSymlinks(filepath.Join(base, "foxray"))
	if err != nil || currentBin != str(plan["previous_binary"]) {
		return errors.New("当前程序入口已变化，取消过期更新")
	}
	currentWeb, err := filepath.EvalSymlinks(filepath.Join(base, "web"))
	if err != nil || currentWeb != str(plan["previous_web"]) {
		return errors.New("当前前端入口已变化，取消过期更新")
	}
	switchTo := func(bin, web string) error {
		if err := atomicLink(bin, filepath.Join(base, "foxray")); err != nil {
			return err
		}
		return atomicLink(web, filepath.Join(base, "web"))
	}
	restart := func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, err := runner.Run(ctx, []string{"systemctl", "restart", "foxray.service"}, "")
		return err
	}
	restartDNS := func() error {
		if !yes(plan["dns_worker"]) {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, err := runner.Run(ctx, []string{"systemctl", "restart", "foxray-dns.service"}, "")
		return err
	}
	captureCall := func(action string) error {
		if str(plan["capture_record"]) == "" {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		_, err := runner.Run(ctx, []string{str(plan["binary"]), "--base", base, "--capture-maintenance", action, "--capture-record", str(plan["capture_record"])}, "")
		return err
	}
	rollback := func() error {
		if err := switchTo(str(plan["previous_binary"]), str(plan["previous_web"])); err != nil {
			return err
		}
		captureErr := captureCall("rollback")
		dnsErr := restartDNS()
		restartErr := restart()
		if err := errors.Join(captureErr, dnsErr, restartErr); err != nil {
			return err
		}
		if str(plan["capture_record"]) != "" {
			if !healthy(str(plan["health"]), str(plan["previous_version"])) {
				return errors.New("回退管理连接验证失败")
			}
			return verifyCaptureBusiness(base, runner)
		}
		return nil
	}
	fail := func(message string) error {
		if err := rollback(); err != nil {
			return fmt.Errorf("%s；旧版本恢复失败：%w", message, err)
		}
		return errors.New(message + "；已恢复旧入口")
	}
	if str(plan["capture_record"]) != "" {
		ctxStop, cancelStop := context.WithTimeout(context.Background(), 20*time.Second)
		_, stopErr := runner.Run(ctxStop, []string{"systemctl", "stop", "foxray.service"}, "")
		cancelStop()
		if stopErr != nil {
			return errors.New("预修复无法暂停管理写入")
		}
		if err = captureCall("checkpoint"); err != nil {
			_ = restart()
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		_, installErr := runner.Run(ctx, []string{str(plan["binary"]), "--base", base, "--install-capture-lifecycle"}, "")
		cancel()
		if installErr != nil {
			return fail("TUN 生命周期助手安装失败")
		}
		if err = captureCall("reconcile"); err != nil {
			return fail("升级前接管基线异常，停止升级")
		}
		if err = restart(); err != nil {
			return fail("预修复管理进程恢复失败")
		}
		if err = captureCall("verify"); err != nil {
			return fail("预修复接管核验失败")
		}
		if err = verifyCaptureBusiness(base, runner); err != nil {
			return fail("预修复网络基线不可用，停止升级")
		}
		// Close pre-repair before taking the usable baseline for the upgrade.
		if err = captureCall("commit"); err != nil {
			return fail("预修复基线提交失败")
		}
		if err = captureCall("checkpoint"); err != nil {
			return err
		}
	}
	if err = switchTo(str(plan["binary"]), str(plan["web"])); err != nil {
		return fail("版本入口切换失败")
	}
	if err = restartDNS(); err != nil {
		return fail("独立 DNS 服务升级失败")
	}
	if err = restart(); err != nil {
		return fail("新版本启动失败")
	}
	if !healthy(str(plan["health"]), version) {
		return fail("新版本健康检查未通过")
	}
	if yes(plan["dns_worker"]) {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		_, dnsErr := runner.Run(ctx, []string{str(plan["binary"]), "--base", base, "--dns-worker-status"}, "")
		cancel()
		if dnsErr != nil {
			return fail("独立 DNS 版本或监听不匹配")
		}
	}
	if err = captureCall("reconcile"); err != nil {
		return fail("接管恢复失败")
	}
	if err = captureCall("verify"); err != nil {
		return fail("接管规则核验失败")
	}
	if str(plan["capture_record"]) != "" {
		if err = verifyCaptureBusiness(base, runner); err != nil {
			return fail("升级后 DNS 或业务路径核验失败")
		}
		unlock, lockErr := lockPlan(filepath.Join(base, "private", "manager-upgrade-commit.lock"))
		if lockErr != nil {
			return fail("无法锁定升级结果")
		}
		defer unlock()
		current := M{}
		_ = readJSON(filepath.Join(base, "private", "manager-upgrade-plan.json"), &current)
		if yes(current["rolled_back"]) {
			return errors.New("升级已被独立看门狗回退")
		}
		if err = captureCall("commit"); err != nil {
			return fail("接管提交失败")
		}
		current["verified"] = true
		if err = writeJSON(filepath.Join(base, "private", "manager-upgrade-plan.json"), current); err != nil {
			return fail("升级结果保存失败")
		}
	}
	return nil
}
func verifyCaptureBusiness(base string, runner Runner) error {
	cfg := M{}
	if err := readJSON(filepath.Join(base, "config.json"), &cfg); err != nil {
		return err
	}
	for _, port := range []int{53, 1057} {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, err := measureDiagnosticDNS(ctx, "127.0.0.1", port, "www.google.com", false)
		cancel()
		if err != nil {
			return errors.New("接管 DNS 查询失败")
		}
	}
	addresses := []string{"https://www.baidu.com/"}
	managed := M{}
	_ = readJSON(filepath.Join(base, "private", "network-managed.json"), &managed)
	if yes(cfg["enabled"]) && yes(cfg["capture_host"]) || len(arr(managed["warp-host"])) > 0 {
		addresses = append(addresses, "https://www.google.com/generate_204")
	}
	for _, address := range addresses {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		_, err := runner.Run(ctx, []string{"curl", "--noproxy", "*", "-4", "--connect-timeout", "5", "--max-time", "15", "--fail", "--silent", "--output", "/dev/null", address}, "")
		cancel()
		if err != nil {
			return errors.New("普通接管路径 HTTPS 验证失败")
		}
	}
	return nil
}
func RollbackManagerUpdate(base string) error {
	if os.Geteuid() != 0 {
		return errors.New("升级回退仅允许 root")
	}
	unlock, err := lockPlan(filepath.Join(base, "private", "manager-upgrade-commit.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	path := filepath.Join(base, "private", "manager-upgrade-plan.json")
	if info, e := os.Lstat(path); e == nil && (!info.Mode().IsRegular() || !securePlan(info)) {
		return errors.New("升级回退计划权限无效")
	}
	plan := M{}
	if err = readJSON(path, &plan); os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if yes(plan["verified"]) {
		return nil
	}
	// The independent timer must fence the updater before restoring links.
	// Both processes serialize their final decision on this same file lock.
	ctxKill, cancelKill := context.WithTimeout(context.Background(), 8*time.Second)
	_, _ = (SystemRunner{}).Run(ctxKill, []string{"systemctl", "kill", "--kill-who=all", "--signal=SIGKILL", "foxray-version-upgrade.service"}, "")
	cancelKill()
	for _, key := range []string{"previous_binary", "previous_web", "binary", "capture_record"} {
		if !insideBase(base, str(plan[key])) {
			return errors.New("回退计划路径无效")
		}
	}
	if err = atomicLink(str(plan["previous_binary"]), filepath.Join(base, "foxray")); err != nil {
		return err
	}
	if err = atomicLink(str(plan["previous_web"]), filepath.Join(base, "web")); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	runner := SystemRunner{}
	_, captureErr := runner.Run(ctx, []string{str(plan["binary"]), "--base", base, "--capture-maintenance", "rollback", "--capture-record", str(plan["capture_record"])}, "")
	var dnsErr error
	if yes(plan["dns_worker"]) {
		dnsCtx, dnsCancel := context.WithTimeout(context.Background(), 20*time.Second)
		_, dnsErr = runner.Run(dnsCtx, []string{"systemctl", "restart", "foxray-dns.service"}, "")
		dnsCancel()
	}
	restartCtx, restartCancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer restartCancel()
	_, restartErr := runner.Run(restartCtx, []string{"systemctl", "restart", "foxray.service"}, "")
	if err = errors.Join(captureErr, dnsErr, restartErr); err != nil {
		return err
	}
	if err = verifyCaptureBusiness(base, runner); err != nil {
		return err
	}
	if !managerHealth(str(plan["health"]), str(plan["previous_version"])) {
		return errors.New("旧版本管理连接恢复未确认")
	}
	plan["rolled_back"] = true
	return writeJSON(path, plan)
}
func ApplyManagerUpdate(base string) error {
	if os.Geteuid() != 0 {
		return errors.New("升级仅允许 root")
	}
	plan := M{}
	if err := readJSON(filepath.Join(base, "private", "manager-upgrade-plan.json"), &plan); err != nil {
		return err
	}
	if now()-num(plan["created_at"]) > 600 {
		return errors.New("更新计划已过期")
	}
	healthy := func(address, version string) bool {
		for i := 0; i < 20; i++ {
			if managerHealth(address, version) {
				return true
			}
			time.Sleep(time.Second)
		}
		return false
	}
	watchdog := "foxray-manager-upgrade-rollback"
	if str(plan["capture_record"]) != "" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, err = (SystemRunner{}).Run(ctx, []string{"systemd-run", "--quiet", "--unit=" + watchdog, "--on-active=300s", exe, "--base", base, "--rollback-manager-update"}, "")
		cancel()
		if err != nil {
			return errors.New("无法创建升级独立回退定时器")
		}
	}
	err := applyManagerPlan(base, plan, SystemRunner{}, healthy)
	dnsReady := err == nil

	result := M{}
	_ = readJSON(filepath.Join(base, "manager-update.json"), &result)
	previousCurrent := result["current"]
	result["current"] = str(plan["version"])
	result["status"] = "current"
	result["checked_at"] = now()
	result["update_available"] = false
	result["message"] = "已更新至 v" + str(plan["version"])
	result["dnsmasq_ready"] = dnsReady
	if err == nil && !dnsReady {
		result["message"] = str(result["message"]) + "；dnsmasq 启动设置未完成，请查看代理 → DNS"
	}
	if err != nil {
		result["current"] = previousCurrent
		result["status"] = "error"
		result["message"] = err.Error()
	}
	_ = writeJSON(filepath.Join(base, "manager-update.json"), result)
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		_, _ = (SystemRunner{}).Run(ctx, []string{"systemctl", "stop", watchdog + ".timer"}, "")
		cancel()
	}
	if err == nil {
		_ = os.Rename(filepath.Join(base, "private", "manager-upgrade-plan.json"), filepath.Join(base, "private", "manager-upgrade-last.json"))
	}
	return err
}
