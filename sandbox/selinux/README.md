# SELinux Hardening for Yuki Cloud Sandboxes

This directory contains the SELinux Type Enforcement (`yuki_sandbox.te`) and File Context (`yuki_sandbox.fc`) policy modules confining the three processes inside every CubeSandbox KVM/PagetableVM microVM:

| Domain | UID | Purpose | Allowed Write Scope |
| :--- | :---: | :--- | :--- |
| `yuki_sandboxd_t` | `999` (`sandboxd`) | Go Guest Agent (`:49990`) managing PTY shells & files | `/workspace`, `/tmp/yuki-sandboxd` |
| `yuki_workspace_t` | `1000` (`workspace`) | Unprivileged AI user shell & Python/Node/Git runtime | `/workspace`, `/tmp` only (no root, no sudo, no `/etc` or TUN access) |
| `yuki_tun_t` | `998` (`yukitun`) | hev-socks5-tunnel forwarder to the configured upstream SOCKS5 | `tun0` char device only |

## Compiling & Installing Inside a SELinux-Enabled Guest Kernel (e.g. OpenCloudOS / RHEL / Debian SELinux)

```bash
# 1. Compile policy package (.pp)
make -f /usr/share/selinux/devel/Makefile yuki_sandbox.pp

# 2. Load compiled module into kernel policy store
semodule -i yuki_sandbox.pp

# 3. Label sandbox port 49990 for yuki_sandboxd_t
semanage port -a -t yuki_sandboxd_port_t -p tcp 49990 || \
semanage port -m -t yuki_sandboxd_port_t -p tcp 49990

# 4. Restore file labels across the rootfs before snapshotting CubeSandbox template
restorecon -RFv /usr/local/bin/yuki-sandboxd /usr/local/bin/hev-socks5-tunnel /etc/yuki-sandbox /workspace
```

Verify enforcement inside the booted microVM:
```bash
getenforce                  # Expect: Enforcing
ps -eZ | grep yuki_sandboxd  # Expect: system_u:system_r:yuki_sandboxd_t:s0
```

The Worker collects denials through the authenticated Guest API. Provision an audit log readable by the sandboxd service account and its SELinux domain. Keep the log writable only by the trusted audit producer, outside the workspace. The default source is `/var/log/audit/audit.log`. Pass `-audit-log /path/to/guest-audit.log` to `yuki-sandboxd` to use a deployment-managed log.
