package gateway

import (
	"context"
	"time"
)

// Recover a previously confirmed configuration after the kernel rules disappear at boot.
func (n *Network) restoreWarpCapture() {
	saved := n.ownedItem("warp-host", "capture")
	if saved == nil {
		return
	}
	a := n.app
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	defer cancel()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if fingerprint(n.ownedItem("warp-host", "capture")) != fingerprint(saved) {
			return
		}
		active, err := a.warpHostTableExists()
		if err == nil && active {
			return
		}
		if err == nil && a.moduleEnabled("warp") && yes(a.warp()["connected"]) {
			n.applySavedWarpCapture(ctx, saved)
			return
		}
		select {
		case <-ctx.Done():
			if a.ctx.Err() == nil {
				a.audit("warp.capture.restore", "等待 WARP 连通超时，接管未恢复", false, nil)
			}
			return
		case <-ticker.C:
		}
	}
}

func (n *Network) applySavedWarpCapture(ctx context.Context, saved M) {
	lan := yes(saved["capture_lan"])
	if lan {
		topology, err := CheckTopology()
		if err != nil || topology.Interface != str(saved["interface"]) || topology.LAN != str(saved["lan_cidr"]) {
			n.app.audit("warp.capture.restore", "LAN 网卡或网段发生变化，请重新预览接管", false, nil)
			return
		}
	}
	plan, err := n.Preview(M{
		"kind": "warp-host", "operation": "enable", "capture_lan": lan,
		"lan_dns_mode": saved["lan_dns_mode"],
	})
	if err == nil && fingerprint(n.ownedItem("warp-host", "capture")) != fingerprint(saved) {
		return
	}
	if err == nil {
		err = n.ApplyProgress(ctx, plan.ID, nil)
	}
	if err == nil {
		err = n.Confirm(plan.ID)
		if err != nil {
			n.mu.Lock()
			if plan.Status == "awaiting_confirmation" {
				n.rollback(plan)
			}
			n.mu.Unlock()
		}
	}
	if err != nil {
		n.app.audit("warp.capture.restore", "开机恢复 WARP 接管失败 · "+err.Error(), false, nil)
		return
	}
	n.app.audit("warp.capture.restore", "已恢复 WARP 接管和 LAN DNS 设置", true, nil)
}
