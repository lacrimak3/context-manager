import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  ArrowLeft,
  Check,
  ChevronRight,
  Copy,
  Folder,
  KeyRound,
  Laptop,
  RefreshCw,
  Server,
  Terminal,
  Trash2,
  X,
} from "lucide-react";
import { ApiError, apiGet, apiPost } from "../api";
import type {
  DeviceInfo,
  DeviceSkillApplyResult,
  DeviceSkillsConfig,
  DevicesResponse,
  HostPeersResponse,
  HostStatus,
  HostsResponse,
  PairingKeyResult,
  PeerInfo,
  SSHHostEntry,
  SkillInfo,
  SkillSource,
  SkillSyncResult,
  ToastTone,
} from "../types";

const STANDARD_TARGETS = ["agents", "claude", "gemini"];

interface SkillFolderNode {
  key: string;
  name: string;
  folders: SkillFolderNode[];
  skills: SkillInfo[];
  allSkills: SkillInfo[];
}

function buildSkillFolderTree(sources: SkillSource[]): SkillFolderNode {
  const root: SkillFolderNode = { key: "", name: "전체", folders: [], skills: [], allSkills: [] };

  const compactNode = (node: SkillFolderNode): SkillFolderNode => {
    node.folders = node.folders.map(compactNode).sort((a, b) => a.name.localeCompare(b.name));
    node.skills.sort((a, b) => a.name.localeCompare(b.name));
    if (node.key && node.skills.length === 0 && node.folders.length === 1) {
      const only = node.folders[0];
      return {
        key: only.key,
        name: node.name,
        folders: only.folders,
        skills: only.skills,
        allSkills: only.allSkills,
      };
    }
    return node;
  };

  for (const src of sources) {
    if (src.skills.length === 0) continue;
    const prefix = src.kind === "own" ? "skills/own" : `skills/vendor/${src.name}`;
    const srcNode: SkillFolderNode = {
      key: prefix,
      name: src.kind === "own" ? "내 스킬" : src.name,
      folders: [],
      skills: [],
      allSkills: [...src.skills],
    };
    const byKey = new Map<string, SkillFolderNode>([[prefix, srcNode]]);

    for (const sk of src.skills) {
      const parentSlash = sk.path.lastIndexOf("/");
      const parentDir = parentSlash > 0 ? sk.path.slice(0, parentSlash) : prefix;
      let rel = "";
      if (parentDir.startsWith(prefix + "/")) {
        rel = parentDir.slice(prefix.length + 1);
      }
      const segments = rel ? rel.split("/").filter(Boolean) : [];
      let cur = srcNode;
      let curKey = prefix;
      for (const seg of segments) {
        curKey = `${curKey}/${seg}`;
        let child = byKey.get(curKey);
        if (!child) {
          child = { key: curKey, name: seg, folders: [], skills: [], allSkills: [] };
          byKey.set(curKey, child);
          cur.folders.push(child);
        }
        child.allSkills.push(sk);
        cur = child;
      }
      cur.skills.push(sk);
    }

    root.folders.push(compactNode(srcNode));
    root.allSkills.push(...src.skills);
  }
  return root;
}

function findFolderTrail(root: SkillFolderNode, targetKey: string): SkillFolderNode[] {
  if (!targetKey || root.key === targetKey) return [root];
  for (const child of root.folders) {
    const sub = findFolderTrail(child, targetKey);
    if (sub.length > 0 && sub[sub.length - 1].key === targetKey) {
      return [root, ...sub];
    }
  }
  return [root];
}

function isSkillEffective(skills: DeviceSkillsConfig, skillId: string, targetKey: string): boolean {
  const inSelected = (skills.selected || []).includes(skillId);
  if (!targetKey) return inSelected;
  const ov = skills.targets?.[targetKey];
  if (ov?.exclude?.includes(skillId)) return false;
  if (ov?.include?.includes(skillId)) return true;
  return inSelected;
}

export function skillTargetSummary(skills: DeviceSkillsConfig, skillId: string): { included: string[]; excluded: string[] } {
  const included: string[] = [];
  const excluded: string[] = [];
  for (const [tk, ov] of Object.entries(skills.targets || {})) {
    if (ov.include?.includes(skillId)) included.push(tk);
    if (ov.exclude?.includes(skillId)) excluded.push(tk);
  }
  included.sort();
  excluded.sort();
  return { included, excluded };
}

export function isSkillActiveAnywhere(skills: DeviceSkillsConfig, skillId: string): boolean {
  const keys = new Set<string>(STANDARD_TARGETS);
  for (const tk of Object.keys(skills.targets || {})) {
    keys.add(tk);
  }
  for (const tk of keys) {
    if (isSkillEffective(skills, skillId, tk)) return true;
  }
  return false;
}

function countActiveSkills(skills: DeviceSkillsConfig): number {
  const candidates = new Set<string>(skills.selected || []);
  for (const ov of Object.values(skills.targets || {})) {
    for (const id of ov.include || []) candidates.add(id);
  }
  let count = 0;
  for (const id of candidates) {
    if (isSkillActiveAnywhere(skills, id)) count++;
  }
  return count;
}

function formatKindLabel(kind: string): string {
  if (kind === "local") return "로컬";
  if (kind === "tailcat") return "페어링";
  if (kind === "ssh") return "SSH";
  return kind;
}

export function formatSyncSummary(res: SkillSyncResult): string {
  const parts: string[] = [];
  if (res.added.length > 0) parts.push(`추가 ${res.added.length}`);
  if (res.updated.length > 0) parts.push(`갱신 ${res.updated.length}`);
  if (res.removed.length > 0) parts.push(`제거 ${res.removed.length}`);
  if (res.conflicts.length > 0) parts.push(`충돌 ${res.conflicts.length}`);
  return parts.length > 0 ? parts.join(" · ") : "변경 없음";
}

export const ConnectHostModal: React.FC<{
  open: boolean;
  onClose: () => void;
  onConnected: (hostId: string) => void;
  onToast: (msg: string, tone?: ToastTone) => void;
}> = ({ open, onClose, onConnected, onToast }) => {
  const [tab, setTab] = useState<"pair" | "ssh">("pair");
  const [name, setName] = useState("");
  const [pairKey, setPairKey] = useState("");
  const [sshHost, setSSHHost] = useState("");
  const [sshOptions, setSSHOptions] = useState<SSHHostEntry[]>([]);
  const [busy, setBusy] = useState(false);
  const [peersData, setPeersData] = useState<HostPeersResponse | null>(null);
  const [issuedKey, setIssuedKey] = useState<PairingKeyResult | null>(null);
  const [copied, setCopied] = useState(false);
  const nameRef = useRef<HTMLInputElement>(null);

  const loadShareState = useCallback(async () => {
    try {
      const data = await apiGet<HostPeersResponse>("host-peers", { host: "local" });
      setPeersData(data);
    } catch {}
  }, []);

  useEffect(() => {
    if (!open) return;
    setName("");
    setPairKey("");
    setSSHHost("");
    setIssuedKey(null);
    setCopied(false);
    setTimeout(() => nameRef.current?.focus(), 10);
    void loadShareState();
    apiGet<{ hosts: SSHHostEntry[] }>("ssh-hosts")
      .then((res) => setSSHOptions(res.hosts || []))
      .catch(() => setSSHOptions([]));
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, busy, onClose, loadShareState]);

  if (!open) return null;

  const handleConnectPair = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim() || !pairKey.trim()) return;
    setBusy(true);
    try {
      const cfg = await apiPost<HostStatus>("hosts/connect-pair", {
        name: name.trim(),
        key: pairKey.trim(),
      });
      onToast(`${cfg.name} 연결 완료`);
      onConnected(cfg.id);
      onClose();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "연결에 실패했습니다", "error");
    } finally {
      setBusy(false);
    }
  };

  const handleConnectSSH = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim() || !sshHost.trim()) return;
    setBusy(true);
    try {
      const cfg = await apiPost<HostStatus>("hosts/connect-ssh", {
        name: name.trim(),
        ssh_host: sshHost.trim(),
      });
      onToast(`${cfg.name} 연결 완료`);
      onConnected(cfg.id);
      onClose();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "SSH 연결에 실패했습니다", "error");
    } finally {
      setBusy(false);
    }
  };

  const handleToggleShare = async (on: boolean) => {
    setBusy(true);
    try {
      await apiPost("host-share", { on }, { host: "local" });
      await loadShareState();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "공유 상태 변경 실패", "error");
    } finally {
      setBusy(false);
    }
  };

  const handleIssueKey = async (kind: "permanent" | "temporary") => {
    setBusy(true);
    try {
      const res = await apiPost<PairingKeyResult>("host-pair-key", { kind }, { host: "local" });
      setIssuedKey(res);
      setCopied(false);
    } catch (err) {
      onToast(err instanceof Error ? err.message : "페어링 키 발급 실패", "error");
    } finally {
      setBusy(false);
    }
  };

  const copyIssued = async () => {
    if (!issuedKey) return;
    try {
      await navigator.clipboard.writeText(issuedKey.key);
      setCopied(true);
    } catch {
      onToast("클립보드 복사 실패", "error");
    }
  };

  const sharing = Boolean(peersData?.share?.sharing);

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4"
      onClick={() => {
        if (!busy) onClose();
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="connect-host-title"
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-md rounded-xl bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 shadow-2xl overflow-hidden"
      >
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-zinc-200 dark:border-zinc-800">
          <h2 id="connect-host-title" className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">
            홈 연결
          </h2>
          <button
            type="button"
            aria-label="닫기"
            disabled={busy}
            onClick={onClose}
            className="p-1 rounded-md text-zinc-400 hover:bg-zinc-100 dark:hover:bg-zinc-800"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="px-5 pt-3">
          <div role="tablist" aria-label="연결 방식" className="inline-flex rounded-lg bg-zinc-100 dark:bg-zinc-800 p-0.5 text-xs">
            <button
              type="button"
              role="tab"
              aria-selected={tab === "pair"}
              onClick={() => setTab("pair")}
              className={`px-3 py-1.5 rounded-md font-medium transition-colors ${
                tab === "pair"
                  ? "bg-white dark:bg-zinc-900 text-zinc-900 dark:text-zinc-100 shadow-sm"
                  : "text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-200"
              }`}
            >
              페어링
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={tab === "ssh"}
              onClick={() => setTab("ssh")}
              className={`px-3 py-1.5 rounded-md font-medium transition-colors ${
                tab === "ssh"
                  ? "bg-white dark:bg-zinc-900 text-zinc-900 dark:text-zinc-100 shadow-sm"
                  : "text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-200"
              }`}
            >
              SSH
            </button>
          </div>
        </div>

        <div className="p-5 space-y-5 max-h-[75vh] overflow-y-auto thin-scroll">
          {tab === "pair" ? (
            <>
              <form onSubmit={handleConnectPair} className="space-y-3">
                <div className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">다른 홈 연결</div>
                <div className="space-y-2">
                  <input
                    ref={nameRef}
                    type="text"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder="홈 이름 (예: office)"
                    aria-label="홈 이름"
                    className="w-full px-3 py-2 text-xs rounded-lg bg-zinc-50 dark:bg-zinc-800 border border-zinc-200 dark:border-zinc-700 focus:outline-none"
                  />
                  <textarea
                    value={pairKey}
                    onChange={(e) => setPairKey(e.target.value)}
                    placeholder="페어링 키 (ctm1:...)"
                    aria-label="페어링 키"
                    rows={3}
                    className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-zinc-50 dark:bg-zinc-800 border border-zinc-200 dark:border-zinc-700 focus:outline-none resize-none"
                  />
                </div>
                <div className="flex justify-end">
                  <button
                    type="submit"
                    disabled={busy || !name.trim() || !pairKey.trim()}
                    className="px-3.5 py-1.5 rounded-lg text-xs font-semibold bg-[var(--blue)] text-white disabled:opacity-50"
                  >
                    {busy ? "연결 중" : "연결"}
                  </button>
                </div>
              </form>

              <div className="pt-4 border-t border-zinc-200 dark:border-zinc-800 space-y-3">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">내 홈 공유</span>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => handleToggleShare(!sharing)}
                    className={`px-2.5 py-1 rounded-md text-xs font-medium transition-colors ${
                      sharing
                        ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
                        : "bg-zinc-100 dark:bg-zinc-800 text-zinc-600 dark:text-zinc-300"
                    }`}
                  >
                    {sharing ? "공유 중" : "공유 시작"}
                  </button>
                </div>

                {sharing && (
                  <div className="flex flex-wrap gap-2">
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => handleIssueKey("permanent")}
                      className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border border-zinc-200 dark:border-zinc-700 hover:bg-zinc-50 dark:hover:bg-zinc-800"
                    >
                      <KeyRound className="w-3.5 h-3.5" />
                      <span>일반 키 발급</span>
                    </button>
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => handleIssueKey("temporary")}
                      className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border border-zinc-200 dark:border-zinc-700 hover:bg-zinc-50 dark:hover:bg-zinc-800"
                    >
                      <KeyRound className="w-3.5 h-3.5" />
                      <span>임시 키 발급</span>
                    </button>
                  </div>
                )}

                {issuedKey && (
                  <div className="p-2.5 rounded-lg bg-zinc-50 dark:bg-zinc-800 border border-zinc-200 dark:border-zinc-700 space-y-2">
                    <div className="flex items-center justify-between text-[11px] text-zinc-500 dark:text-zinc-400">
                      <span>{issuedKey.kind === "temporary" ? "임시 (1회성)" : "일반 (영구)"}</span>
                      <button
                        type="button"
                        onClick={copyIssued}
                        className="inline-flex items-center gap-1 text-xs font-medium text-zinc-700 dark:text-zinc-200 hover:underline"
                      >
                        {copied ? <Check className="w-3 h-3" /> : <Copy className="w-3 h-3" />}
                        <span>{copied ? "복사됨" : "복사"}</span>
                      </button>
                    </div>
                    <div className="text-[11px] font-mono break-all text-zinc-800 dark:text-zinc-200 select-all">
                      {issuedKey.key}
                    </div>
                  </div>
                )}
              </div>
            </>
          ) : (
            <form onSubmit={handleConnectSSH} className="space-y-3">
              <div className="space-y-2">
                <input
                  ref={nameRef}
                  type="text"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="홈 이름 (예: server)"
                  aria-label="홈 이름"
                  className="w-full px-3 py-2 text-xs rounded-lg bg-zinc-50 dark:bg-zinc-800 border border-zinc-200 dark:border-zinc-700 focus:outline-none"
                />
                <input
                  type="text"
                  value={sshHost}
                  onChange={(e) => setSSHHost(e.target.value)}
                  placeholder="user@host"
                  aria-label="SSH 호스트"
                  className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-zinc-50 dark:bg-zinc-800 border border-zinc-200 dark:border-zinc-700 focus:outline-none"
                />
              </div>

              {sshOptions.length > 0 && (
                <div className="space-y-1">
                  <div className="text-[11px] text-zinc-500 dark:text-zinc-400">SSH 설정 항목</div>
                  <div className="max-h-40 overflow-y-auto thin-scroll border border-zinc-200 dark:border-zinc-800 rounded-lg divide-y divide-zinc-100 dark:divide-zinc-800">
                    {sshOptions.map((opt) => (
                      <button
                        key={opt.alias}
                        type="button"
                        onClick={() => {
                          setSSHHost(opt.alias);
                          if (!name.trim()) setName(opt.alias);
                        }}
                        className="w-full flex items-center justify-between px-3 py-2 text-left text-xs hover:bg-zinc-50 dark:hover:bg-zinc-800"
                      >
                        <span className="inline-flex items-center gap-1.5 font-medium text-zinc-800 dark:text-zinc-200">
                          <Terminal className="w-3.5 h-3.5 text-zinc-400" />
                          <span>{opt.alias}</span>
                        </span>
                        <span className="text-[11px] font-mono text-zinc-400 truncate max-w-[55%]">
                          {opt.user ? `${opt.user}@` : ""}{opt.hostname || ""}
                        </span>
                      </button>
                    ))}
                  </div>
                </div>
              )}

              <div className="flex justify-end pt-1">
                <button
                  type="submit"
                  disabled={busy || !name.trim() || !sshHost.trim()}
                  className="px-3.5 py-1.5 rounded-lg text-xs font-semibold bg-[var(--blue)] text-white disabled:opacity-50"
                >
                  {busy ? "연결 중" : "연결"}
                </button>
              </div>
            </form>
          )}
        </div>
      </div>
    </div>
  );
};

export const HostsView: React.FC<{
  activeHost: string;
  selectedDeviceId?: string;
  refreshTick?: number;
  onSelectHost: (hostId: string) => void;
  onSelectDevice?: (deviceId: string) => void;
  onOpenConnect: () => void;
  onHostsChanged: () => void;
  onToast: (msg: string, tone?: ToastTone) => void;
}> = ({
  activeHost,
  selectedDeviceId = "",
  refreshTick = 0,
  onSelectHost,
  onSelectDevice,
  onOpenConnect,
  onHostsChanged,
  onToast,
}) => {
  const [hostsData, setHostsData] = useState<HostsResponse | null>(null);
  const [peersData, setPeersData] = useState<HostPeersResponse | null>(null);
  const [devicesData, setDevicesData] = useState<DevicesResponse | null>(null);
  const [issuedKey, setIssuedKey] = useState<PairingKeyResult | null>(null);
  const [copied, setCopied] = useState(false);
  const [busy, setBusy] = useState(false);
  const [activeDeviceId, setActiveDeviceId] = useState<string>(selectedDeviceId);
  const [activeTargetTab, setActiveTargetTab] = useState<string>("");
  const [skillFolderKey, setSkillFolderKey] = useState<string>("");
  const [copySourceId, setCopySourceId] = useState<string>("");
  const [deviceError, setDeviceError] = useState<string>("");
  const [confirmRemove, setConfirmRemove] = useState<HostStatus | null>(null);
  const [confirmRevokePeer, setConfirmRevokePeer] = useState<{ id: string; name: string } | null>(null);
  const [confirmCopy, setConfirmCopy] = useState<{ from: DeviceInfo; to: DeviceInfo } | null>(null);
  const [pendingConflictAction, setPendingConflictAction] = useState<{
    conflicts: string[];
    retry: () => Promise<void>;
  } | null>(null);
  const [confirmSyncConflicts, setConfirmSyncConflicts] = useState<string[] | null>(null);
  const cancelRemoveRef = useRef<HTMLButtonElement>(null);
  const cancelCopyRef = useRef<HTMLButtonElement>(null);
  const cancelRevokeRef = useRef<HTMLButtonElement>(null);
  const cancelConflictRef = useRef<HTMLButtonElement>(null);
  const loadSeqRef = useRef(0);

  const loadAll = useCallback(async (targetHost: string) => {
    const seq = ++loadSeqRef.current;
    try {
      const [hRes, pRes, dResult] = await Promise.all([
        apiGet<HostsResponse>("hosts"),
        apiGet<HostPeersResponse>("host-peers", { host: targetHost }),
        apiGet<DevicesResponse>("devices", { host: targetHost })
          .then((data) => ({ data, error: "" }))
          .catch((err) => ({ data: null, error: err instanceof Error ? err.message : "기기 정보를 불러오지 못했습니다" })),
      ]);
      if (seq !== loadSeqRef.current) return;
      setHostsData(hRes);
      setPeersData(pRes);
      setDevicesData(dResult.data);
      if (dResult.error && pRes.share?.role !== "temporary") {
        setDeviceError(dResult.error);
      }
    } catch (err) {
      if (seq !== loadSeqRef.current) return;
      onToast(err instanceof Error ? err.message : "홈 정보를 불러오지 못했습니다", "error");
    }
  }, [onToast]);

  useEffect(() => {
    setPeersData(null);
    setDevicesData(null);
    setIssuedKey(null);
    setCopied(false);
    setDeviceError("");
    setSkillFolderKey("");
    void loadAll(activeHost);
  }, [activeHost, loadAll]);

  useEffect(() => {
    if (refreshTick <= 0) return;
    void loadAll(activeHost);
  }, [refreshTick, activeHost, loadAll]);

  useEffect(() => {
    if (selectedDeviceId) {
      setActiveDeviceId(selectedDeviceId);
    }
  }, [selectedDeviceId]);

  const devices = devicesData?.devices || [];

  useEffect(() => {
    if (devices.length === 0) return;
    if (activeDeviceId && devices.some((d) => d.id === activeDeviceId)) return;
    const selfDev = devices.find((d) => d.self) || devices[0];
    setActiveDeviceId(selfDev.id);
  }, [devices, activeDeviceId]);

  const selectedDevice = useMemo(
    () => devices.find((d) => d.id === activeDeviceId) || devices[0] || null,
    [devices, activeDeviceId],
  );

  const copyCandidates = useMemo(
    () => (selectedDevice ? devices.filter((d) => d.id !== selectedDevice.id) : []),
    [devices, selectedDevice],
  );

  useEffect(() => {
    if (copyCandidates.length === 0) {
      setCopySourceId("");
      return;
    }
    if (!copyCandidates.some((d) => d.id === copySourceId)) {
      setCopySourceId(copyCandidates[0].id);
    }
  }, [copyCandidates, copySourceId]);

  const targetTabs = useMemo(() => {
    const keys = [...STANDARD_TARGETS];
    const seen = new Set(keys);
    if (selectedDevice?.skills?.targets) {
      for (const tk of Object.keys(selectedDevice.skills.targets).sort()) {
        if (!seen.has(tk)) {
          seen.add(tk);
          keys.push(tk);
        }
      }
    }
    if (selectedDevice?.self && devicesData?.targets) {
      for (const t of devicesData.targets) {
        if (!seen.has(t.key)) {
          seen.add(t.key);
          keys.push(t.key);
        }
      }
    }
    return keys;
  }, [selectedDevice, devicesData]);

  useEffect(() => {
    if (activeTargetTab && !targetTabs.includes(activeTargetTab)) {
      setActiveTargetTab("");
    }
  }, [targetTabs, activeTargetTab]);

  useEffect(() => {
    if (!confirmRemove) return;
    setTimeout(() => cancelRemoveRef.current?.focus(), 0);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) setConfirmRemove(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [confirmRemove, busy]);

  useEffect(() => {
    if (!confirmCopy) return;
    setTimeout(() => cancelCopyRef.current?.focus(), 0);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) setConfirmCopy(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [confirmCopy, busy]);

  useEffect(() => {
    if (!confirmRevokePeer) return;
    setTimeout(() => cancelRevokeRef.current?.focus(), 0);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) setConfirmRevokePeer(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [confirmRevokePeer, busy]);

  useEffect(() => {
    if (!pendingConflictAction) return;
    setTimeout(() => cancelConflictRef.current?.focus(), 0);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) setPendingConflictAction(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [pendingConflictAction, busy]);

  const selectDevice = (id: string) => {
    setActiveDeviceId(id);
    setActiveTargetTab("");
    setDeviceError("");
    onSelectDevice?.(id);
  };

  const handleSetDefault = async (id: string) => {
    setBusy(true);
    try {
      await apiPost("hosts/default", { id });
      await loadAll(activeHost);
      onHostsChanged();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "기본 홈 변경 실패", "error");
    } finally {
      setBusy(false);
    }
  };

  const handleRemove = async () => {
    if (!confirmRemove) return;
    setBusy(true);
    try {
      const targetId = confirmRemove.id;
      await apiPost("hosts/remove", { id: targetId });
      setConfirmRemove(null);
      if (activeHost === targetId) {
        onSelectHost("local");
      } else {
        await loadAll(activeHost);
      }
      onHostsChanged();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "연결 삭제 실패", "error");
    } finally {
      setBusy(false);
    }
  };

  const handleToggleShare = async (on: boolean) => {
    setBusy(true);
    try {
      await apiPost("host-share", { on }, { host: activeHost });
      await loadAll(activeHost);
    } catch (err) {
      onToast(err instanceof Error ? err.message : "공유 상태 변경 실패", "error");
    } finally {
      setBusy(false);
    }
  };

  const handleIssueKey = async (kind: "permanent" | "temporary") => {
    setBusy(true);
    try {
      const res = await apiPost<PairingKeyResult>("host-pair-key", { kind }, { host: activeHost });
      setIssuedKey(res);
      setCopied(false);
    } catch (err) {
      onToast(err instanceof Error ? err.message : "페어링 키 발급 실패", "error");
    } finally {
      setBusy(false);
    }
  };

  const handleRevokePeer = async (peerId: string) => {
    setBusy(true);
    try {
      await apiPost("host-peer-revoke", { peer_id: peerId }, { host: activeHost });
      setConfirmRevokePeer(null);
      if (activeDeviceId === peerId) {
        setActiveDeviceId("host");
        onSelectDevice?.("host");
      }
      await loadAll(activeHost);
    } catch (err) {
      onToast(err instanceof Error ? err.message : "기기 해지 실패", "error");
    } finally {
      setBusy(false);
    }
  };

  const handleSyncSkills = async (replace: boolean) => {
    setBusy(true);
    try {
      const res = await apiPost<SkillSyncResult>("skill-sync", { replace }, { host: activeHost });
      setConfirmSyncConflicts(null);
      if (res.conflicts.length > 0 && !replace) {
        setConfirmSyncConflicts(res.conflicts);
        return;
      }
      onToast(`스킬 동기화: ${formatSyncSummary(res)}`);
    } catch (err) {
      onToast(err instanceof Error ? err.message : "스킬 동기화 실패", "error");
    } finally {
      setBusy(false);
    }
  };

  const handleDeviceSkillError = (err: unknown, retryWithReplace?: () => Promise<void>) => {
    if (err instanceof ApiError && err.code === "conflict" && err.conflicts && err.conflicts.length > 0 && retryWithReplace) {
      setDeviceError("로컬 파일 충돌");
      setPendingConflictAction({ conflicts: err.conflicts, retry: retryWithReplace });
      return;
    }
    const msg = err instanceof Error ? err.message : "스킬 설정 반영 실패";
    setDeviceError(msg);
  };

  const handleToggleDeviceSkill = async (device: DeviceInfo, skillId: string, on: boolean, target: string, replace = false) => {
    setBusy(true);
    setDeviceError("");
    try {
      await apiPost<DeviceSkillApplyResult>(
        "device-skills/toggle",
        {
          device_id: device.id,
          patterns: [skillId],
          target,
          on,
          replace,
        },
        { host: activeHost },
      );
      setPendingConflictAction(null);
      await loadAll(activeHost);
    } catch (err) {
      handleDeviceSkillError(err, replace ? undefined : () => handleToggleDeviceSkill(device, skillId, on, target, true));
    } finally {
      setBusy(false);
    }
  };

  const handleCopyDeviceSkills = async (from: DeviceInfo, to: DeviceInfo, replace = false) => {
    setBusy(true);
    setDeviceError("");
    try {
      const res = await apiPost<DeviceSkillApplyResult>(
        "device-skills/copy",
        {
          from_device_id: from.id,
          to_device_id: to.id,
          replace,
        },
        { host: activeHost },
      );
      setConfirmCopy(null);
      setPendingConflictAction(null);
      await loadAll(activeHost);
      const skipped = res.sync?.skipped_targets || [];
      if (skipped.length > 0) {
        onToast(`${from.name} 설정을 ${to.name}에 반영했습니다 (건너뛴 위치: ${skipped.join(", ")})`);
      } else {
        onToast(`${from.name} 설정을 ${to.name}에 반영했습니다 (${formatSyncSummary(res.sync)})`);
      }
    } catch (err) {
      setConfirmCopy(null);
      handleDeviceSkillError(err, replace ? undefined : () => handleCopyDeviceSkills(from, to, true));
    } finally {
      setBusy(false);
    }
  };

  const activeHostEntry = hostsData?.hosts.find((h) => h.id === activeHost);
  const isTemp = peersData?.share?.role === "temporary";
  const sharing = Boolean(peersData?.share?.sharing);
  const tempPeers: PeerInfo[] = (peersData?.peers || []).filter((p) => p.role === "temporary");
  const catalogSources = devicesData?.catalog || [];
  const skillTree = useMemo(() => buildSkillFolderTree(catalogSources), [catalogSources]);
  const folderTrail = useMemo(() => findFolderTrail(skillTree, skillFolderKey), [skillTree, skillFolderKey]);
  const currentFolder = folderTrail[folderTrail.length - 1];

  return (
    <div className="max-w-3xl mx-auto px-4 sm:px-6 py-7 space-y-8">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-bold tracking-tight">홈·기기 관리</h1>
        <div className="flex flex-wrap items-center gap-2">
          {!isTemp && (
            <button
              type="button"
              disabled={busy}
              onClick={() => handleSyncSkills(false)}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border border-[var(--border)] hover:bg-[var(--hover)]"
            >
              <RefreshCw className="w-3.5 h-3.5" />
              <span>이 기기에 스킬 동기화</span>
            </button>
          )}
          <button
            type="button"
            onClick={onOpenConnect}
            className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-[var(--blue)] text-white hover:opacity-90"
          >
            + 홈 연결
          </button>
        </div>
      </div>

      <section className="space-y-2.5">
        <h2 className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">등록된 홈</h2>
        {!hostsData ? (
          <div className="text-xs text-zinc-400">불러오는 중</div>
        ) : (
          <div className="border border-[var(--border)] rounded-xl divide-y divide-[var(--border)] overflow-hidden">
            {hostsData.hosts.map((h) => {
              const selected = h.id === activeHost;
              return (
                <button
                  key={h.id}
                  type="button"
                  aria-pressed={selected}
                  onClick={() => {
                    if (!selected) onSelectHost(h.id);
                  }}
                  className={`w-full flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-[var(--blue)] ${
                    selected
                      ? "bg-zinc-50 dark:bg-zinc-800/60"
                      : "hover:bg-[var(--hover)]"
                  }`}
                >
                  <div className="flex items-center gap-2.5 min-w-0">
                    <Server className="w-4 h-4 text-zinc-400 shrink-0" />
                    <div className="flex flex-wrap items-center gap-2 min-w-0">
                      <span className="text-sm font-medium text-zinc-900 dark:text-zinc-100 truncate">
                        {h.name}
                      </span>
                      <span className="text-[11px] px-1.5 py-0.5 rounded bg-zinc-100 dark:bg-zinc-800 text-zinc-600 dark:text-zinc-300">
                        {formatKindLabel(h.kind)}
                      </span>
                      <span className={`inline-flex items-center gap-1 text-[11px] ${h.online ? "text-emerald-600 dark:text-emerald-400" : "text-zinc-400"}`}>
                        <span className={`w-1.5 h-1.5 rounded-full ${h.online ? "bg-emerald-500" : "bg-zinc-400"}`} />
                        <span>{h.online ? "온라인" : "오프라인"}</span>
                      </span>
                      {h.default && (
                        <span className="text-[11px] px-1.5 py-0.5 rounded bg-indigo-500/15 text-indigo-700 dark:text-indigo-300 font-medium">
                          기본 홈
                        </span>
                      )}
                    </div>
                  </div>
                  {selected && (
                    <span className="inline-flex items-center gap-1 text-xs font-medium text-zinc-700 dark:text-zinc-200 shrink-0">
                      <Check className="w-3.5 h-3.5" />
                      <span>선택됨</span>
                    </span>
                  )}
                </button>
              );
            })}
          </div>
        )}
      </section>

      <section className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2 pb-3 border-b border-[var(--border)]">
          <div className="flex flex-wrap items-center gap-2 min-w-0">
            <h2 className="text-sm font-semibold text-zinc-900 dark:text-zinc-100 truncate">
              {activeHostEntry?.name ?? activeHost}
            </h2>
            {activeHostEntry && (
              <span className="text-[11px] px-1.5 py-0.5 rounded bg-zinc-100 dark:bg-zinc-800 text-zinc-600 dark:text-zinc-300">
                {formatKindLabel(activeHostEntry.kind)}
              </span>
            )}
            {activeHostEntry?.default && (
              <span className="text-[11px] px-1.5 py-0.5 rounded bg-indigo-500/15 text-indigo-700 dark:text-indigo-300 font-medium">
                기본 홈
              </span>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {activeHostEntry && !activeHostEntry.default && (
              <button
                type="button"
                disabled={busy}
                onClick={() => handleSetDefault(activeHostEntry.id)}
                className="px-2.5 py-1 rounded-md text-xs font-medium border border-[var(--border)] hover:bg-[var(--hover)]"
              >
                기본 홈 지정
              </button>
            )}
            {activeHostEntry && activeHostEntry.id !== "local" && (
              <button
                type="button"
                disabled={busy}
                onClick={() => setConfirmRemove(activeHostEntry)}
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded-md text-xs font-medium text-red-600 dark:text-red-400 border border-red-200 dark:border-red-500/30 hover:bg-red-50 dark:hover:bg-red-500/10"
              >
                <Trash2 className="w-3.5 h-3.5" />
                <span>연결 삭제</span>
              </button>
            )}
          </div>
        </div>

        <div className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">공유 및 연결된 기기</h3>
            {peersData && !isTemp && (
              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => handleToggleShare(!sharing)}
                  className={`px-2.5 py-1 rounded-md text-xs font-medium ${
                    sharing
                      ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
                      : "bg-zinc-100 dark:bg-zinc-800 text-zinc-600 dark:text-zinc-300"
                  }`}
                >
                  {sharing ? "공유 중" : "공유 시작"}
                </button>
                {sharing && (
                  <>
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => handleIssueKey("permanent")}
                      className="px-2.5 py-1 rounded-md text-xs font-medium border border-[var(--border)] hover:bg-[var(--hover)]"
                    >
                      일반 키 발급
                    </button>
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => handleIssueKey("temporary")}
                      className="px-2.5 py-1 rounded-md text-xs font-medium border border-[var(--border)] hover:bg-[var(--hover)]"
                    >
                      임시 키 발급
                    </button>
                  </>
                )}
              </div>
            )}
          </div>

          {!peersData ? (
            <div className="text-xs text-zinc-400">불러오는 중</div>
          ) : isTemp ? (
            <div className="px-4 py-3 rounded-xl border border-[var(--border)] text-xs text-zinc-500 dark:text-zinc-400">
              임시 피어 권한으로 연결됨
            </div>
          ) : (
            <>
              {issuedKey && (
                <div className="p-3 rounded-xl bg-zinc-50 dark:bg-zinc-800 border border-[var(--border)] space-y-2">
                  <div className="flex items-center justify-between text-xs text-zinc-500 dark:text-zinc-400">
                    <span>{issuedKey.kind === "temporary" ? "임시 (1회성)" : "일반 (영구)"}</span>
                    <button
                      type="button"
                      onClick={async () => {
                        try {
                          await navigator.clipboard.writeText(issuedKey.key);
                          setCopied(true);
                        } catch {
                          onToast("클립보드 복사 실패", "error");
                        }
                      }}
                      className="inline-flex items-center gap-1 font-medium text-zinc-700 dark:text-zinc-200 hover:underline"
                    >
                      {copied ? <Check className="w-3.5 h-3.5" /> : <Copy className="w-3.5 h-3.5" />}
                      <span>{copied ? "복사됨" : "복사"}</span>
                    </button>
                  </div>
                  <div className="text-[11px] font-mono break-all select-all">{issuedKey.key}</div>
                </div>
              )}

              {devices.length === 0 ? (
                deviceError ? (
                  <div
                    role="alert"
                    className="flex items-start gap-2 px-3 py-2.5 rounded-lg bg-red-50 dark:bg-red-950/50 border border-red-200 dark:border-red-900 text-xs text-red-700 dark:text-red-300"
                  >
                    <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
                    <span className="break-words">{deviceError}</span>
                  </div>
                ) : (
                  <div className="px-4 py-6 rounded-xl border border-[var(--border)] text-center text-xs text-zinc-400">
                    등록된 기기 없음
                  </div>
                )
              ) : (
                <div className="border border-[var(--border)] rounded-xl divide-y divide-[var(--border)] overflow-hidden">
                  {devices.map((dev) => {
                    const selected = selectedDevice?.id === dev.id;
                    const activeCount = countActiveSkills(dev.skills);
                    return (
                      <button
                        key={dev.id}
                        type="button"
                        aria-pressed={selected}
                        onClick={() => selectDevice(dev.id)}
                        className={`w-full flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-[var(--blue)] ${
                          selected
                            ? "bg-zinc-50 dark:bg-zinc-800/60"
                            : "hover:bg-[var(--hover)]"
                        }`}
                      >
                        <div className="flex items-center gap-2.5 min-w-0">
                          {dev.kind === "host" ? (
                            <Server className={`w-4 h-4 shrink-0 ${dev.online ? "text-zinc-500 dark:text-zinc-300" : "text-zinc-300 dark:text-zinc-600"}`} />
                          ) : (
                            <Laptop className={`w-4 h-4 shrink-0 ${dev.online ? "text-zinc-500 dark:text-zinc-300" : "text-zinc-300 dark:text-zinc-600"}`} />
                          )}
                          <div className="flex flex-wrap items-center gap-2 min-w-0">
                            <span className={`text-sm font-medium truncate ${dev.online ? "text-zinc-900 dark:text-zinc-100" : "text-zinc-500 dark:text-zinc-400"}`}>
                              {dev.name}
                            </span>
                            <span className="text-[11px] px-1.5 py-0.5 rounded bg-zinc-100 dark:bg-zinc-800 text-zinc-600 dark:text-zinc-300">
                              {dev.kind === "host" ? "호스트" : "영구"}
                            </span>
                            {dev.self && (
                              <span className="text-[11px] px-1.5 py-0.5 rounded bg-indigo-500/15 text-indigo-700 dark:text-indigo-300 font-medium">
                                이 기기
                              </span>
                            )}
                            <span className={`inline-flex items-center gap-1 text-[11px] ${dev.online ? "text-emerald-600 dark:text-emerald-400" : "text-zinc-400"}`}>
                              <span className={`w-1.5 h-1.5 rounded-full ${dev.online ? "bg-emerald-500" : "bg-zinc-400"}`} />
                              <span>{dev.online ? "온라인" : "오프라인"}</span>
                            </span>
                          </div>
                        </div>
                        <div className="flex items-center gap-2 shrink-0">
                          <span className="text-xs text-zinc-500 dark:text-zinc-400 tabular-nums">
                            스킬 {activeCount}
                          </span>
                          {selected && (
                            <span className="inline-flex items-center gap-1 text-xs font-medium text-zinc-700 dark:text-zinc-200">
                              <Check className="w-3.5 h-3.5" />
                              <span>선택됨</span>
                            </span>
                          )}
                        </div>
                      </button>
                    );
                  })}
                </div>
              )}

              {selectedDevice && (
                <div
                  className={`rounded-xl border border-[var(--border)] p-4 sm:p-5 space-y-5 ${
                    selectedDevice.online
                      ? "bg-white/60 dark:bg-zinc-900/60"
                      : "bg-zinc-50/70 dark:bg-zinc-900/30"
                  }`}
                >
                  <div className="flex flex-wrap items-center justify-between gap-2 pb-3 border-b border-[var(--border)]">
                    <div className="flex flex-wrap items-center gap-2 min-w-0">
                      <h4 className={`text-sm font-semibold truncate ${selectedDevice.online ? "text-zinc-900 dark:text-zinc-100" : "text-zinc-500 dark:text-zinc-400"}`}>
                        {selectedDevice.name} 설정
                      </h4>
                      <span className="text-[11px] px-1.5 py-0.5 rounded bg-zinc-100 dark:bg-zinc-800 text-zinc-600 dark:text-zinc-300">
                        {selectedDevice.kind === "host" ? "호스트" : "영구"}
                      </span>
                      <span className={`inline-flex items-center gap-1 text-[11px] font-medium ${selectedDevice.online ? "text-emerald-600 dark:text-emerald-400" : "text-zinc-400"}`}>
                        <span className={`w-1.5 h-1.5 rounded-full ${selectedDevice.online ? "bg-emerald-500" : "bg-zinc-400"}`} />
                        <span>{selectedDevice.online ? "온라인" : "오프라인"}</span>
                      </span>
                      {!selectedDevice.online && (
                        <span className="text-[11px] px-1.5 py-0.5 rounded bg-zinc-200/70 dark:bg-zinc-800 text-zinc-500 dark:text-zinc-400">
                          읽기 전용
                        </span>
                      )}
                    </div>
                    {selectedDevice.kind === "peer" && (
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => setConfirmRevokePeer({ id: selectedDevice.id, name: selectedDevice.name })}
                        className="px-2.5 py-1 rounded-md text-xs font-medium text-red-600 dark:text-red-400 border border-red-200 dark:border-red-500/30 hover:bg-red-50 dark:hover:bg-red-500/10"
                      >
                        기기 해지
                      </button>
                    )}
                  </div>

                  {deviceError && (
                    <div
                      role="alert"
                      className="flex items-start gap-2 px-3 py-2.5 rounded-lg bg-red-50 dark:bg-red-950/50 border border-red-200 dark:border-red-900 text-xs text-red-700 dark:text-red-300"
                    >
                      <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
                      <span className="break-words">{deviceError}</span>
                    </div>
                  )}

                  <div className="space-y-4">
                    <div className="flex flex-wrap items-center justify-between gap-3">
                      <h5 className="text-xs font-semibold uppercase tracking-wider text-zinc-500 dark:text-zinc-400">
                        스킬 관리
                      </h5>
                      {selectedDevice.online && copyCandidates.length > 0 && (
                        <div className="flex flex-wrap items-center gap-2">
                          <select
                            aria-label="복사할 원본 기기"
                            value={copySourceId}
                            disabled={busy}
                            onChange={(e) => setCopySourceId(e.target.value)}
                            className="px-2.5 py-1.5 rounded-lg text-xs bg-zinc-50 dark:bg-zinc-800 border border-[var(--border)] disabled:opacity-50"
                          >
                            {copyCandidates.map((cand) => (
                              <option key={cand.id} value={cand.id}>
                                {cand.name} ({cand.online ? "온라인" : "오프라인"} · 스킬 {countActiveSkills(cand.skills)})
                              </option>
                            ))}
                          </select>
                          <button
                            type="button"
                            disabled={busy || !copySourceId}
                            onClick={() => {
                              const from = copyCandidates.find((c) => c.id === copySourceId);
                              if (from) setConfirmCopy({ from, to: selectedDevice });
                            }}
                            className="px-2.5 py-1.5 rounded-lg text-xs font-medium border border-[var(--border)] hover:bg-[var(--hover)] disabled:opacity-50"
                          >
                            덮어쓰기 복사
                          </button>
                        </div>
                      )}
                    </div>

                    <div role="tablist" aria-label="스킬 설치 위치" className="flex flex-wrap gap-1 p-1 rounded-lg bg-zinc-100 dark:bg-zinc-800">
                      <button
                        type="button"
                        role="tab"
                        aria-selected={activeTargetTab === ""}
                        onClick={() => setActiveTargetTab("")}
                        className={`px-2.5 py-1 rounded-md text-xs font-medium transition-colors ${
                          activeTargetTab === ""
                            ? "bg-white dark:bg-zinc-900 text-zinc-900 dark:text-zinc-100 shadow-sm"
                            : "text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-200"
                        }`}
                      >
                        공통
                      </button>
                      {targetTabs.map((tk) => {
                        const ov = selectedDevice.skills.targets?.[tk];
                        const ovCount = (ov?.include?.length || 0) + (ov?.exclude?.length || 0);
                        return (
                          <button
                            key={tk}
                            type="button"
                            role="tab"
                            aria-selected={activeTargetTab === tk}
                            onClick={() => setActiveTargetTab(tk)}
                            className={`px-2.5 py-1 rounded-md text-xs font-medium transition-colors max-w-[14rem] truncate ${
                              activeTargetTab === tk
                                ? "bg-white dark:bg-zinc-900 text-zinc-900 dark:text-zinc-100 shadow-sm"
                                : "text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-200"
                            }`}
                          >
                            {tk}{ovCount > 0 ? ` · ${ovCount}` : ""}
                          </button>
                        );
                      })}
                    </div>

                    {skillTree.allSkills.length === 0 ? (
                      <div className="py-6 text-center text-xs text-zinc-400">보관된 스킬 없음</div>
                    ) : (
                      <div className="space-y-2.5">
                        {folderTrail.length > 1 && (
                          <div className="flex flex-wrap items-center gap-1 text-xs">
                            <button
                              type="button"
                              aria-label="상위 폴더"
                              onClick={() => setSkillFolderKey(folderTrail[folderTrail.length - 2].key)}
                              className="p-1 rounded-md text-zinc-500 hover:text-zinc-900 dark:hover:text-zinc-100 hover:bg-[var(--hover)]"
                            >
                              <ArrowLeft className="w-3.5 h-3.5" />
                            </button>
                            {folderTrail.map((node, idx) => {
                              const isLast = idx === folderTrail.length - 1;
                              return (
                                <React.Fragment key={node.key || "root"}>
                                  {idx > 0 && <ChevronRight className="w-3 h-3 text-zinc-400 shrink-0" />}
                                  {isLast ? (
                                    <span className="font-semibold text-zinc-900 dark:text-zinc-100 px-1">
                                      {node.name}
                                    </span>
                                  ) : (
                                    <button
                                      type="button"
                                      onClick={() => setSkillFolderKey(node.key)}
                                      className="px-1 py-0.5 rounded text-zinc-500 hover:text-zinc-900 dark:hover:text-zinc-100 hover:bg-[var(--hover)]"
                                    >
                                      {node.name}
                                    </button>
                                  )}
                                </React.Fragment>
                              );
                            })}
                          </div>
                        )}

                        <div className="border border-[var(--border)] rounded-lg divide-y divide-[var(--border)] overflow-hidden">
                          {currentFolder.folders.map((folder) => {
                            let activeInFolder = 0;
                            for (const sk of folder.allSkills) {
                              if (isSkillEffective(selectedDevice.skills, sk.id, activeTargetTab)) {
                                activeInFolder++;
                              }
                            }
                            return (
                              <button
                                key={folder.key}
                                type="button"
                                onClick={() => setSkillFolderKey(folder.key)}
                                className="w-full flex items-center justify-between gap-3 px-3.5 py-2.5 text-left transition-colors hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-[var(--blue)]"
                              >
                                <div className="flex items-center gap-2.5 min-w-0">
                                  <Folder className="w-4 h-4 text-zinc-400 shrink-0" />
                                  <span className="text-xs font-medium text-zinc-900 dark:text-zinc-100 truncate">
                                    {folder.name}
                                  </span>
                                </div>
                                <div className="flex items-center gap-2 shrink-0">
                                  <span
                                    className={`text-xs tabular-nums ${
                                      activeInFolder > 0
                                        ? "text-emerald-600 dark:text-emerald-400 font-medium"
                                        : "text-zinc-400"
                                    }`}
                                  >
                                    켜짐 {activeInFolder} / {folder.allSkills.length}
                                  </span>
                                  <ChevronRight className="w-3.5 h-3.5 text-zinc-400" />
                                </div>
                              </button>
                            );
                          })}

                          {currentFolder.skills.map((sk) => {
                            const isOn = isSkillEffective(selectedDevice.skills, sk.id, activeTargetTab);
                            const inSelected = (selectedDevice.skills.selected || []).includes(sk.id);
                            const targetOv = activeTargetTab ? selectedDevice.skills.targets?.[activeTargetTab] : undefined;
                            const isIncludedHere = Boolean(targetOv?.include?.includes(sk.id));
                            const isExcludedHere = Boolean(targetOv?.exclude?.includes(sk.id));
                            const summary = !activeTargetTab ? skillTargetSummary(selectedDevice.skills, sk.id) : null;
                            const rowBody = (
                              <div className="min-w-0 flex-1">
                                <div className="flex flex-wrap items-center gap-1.5">
                                  <span className={`text-xs font-medium truncate ${selectedDevice.online ? "text-zinc-900 dark:text-zinc-100" : "text-zinc-600 dark:text-zinc-400"}`}>
                                    {sk.name}
                                  </span>
                                  <span className="text-[11px] font-mono text-zinc-400 truncate">
                                    {sk.id}
                                  </span>
                                  {activeTargetTab && isIncludedHere && (
                                    <span className="text-[10px] px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 font-medium">
                                      이 위치 포함
                                    </span>
                                  )}
                                  {activeTargetTab && isExcludedHere && (
                                    <span className="text-[10px] px-1.5 py-0.5 rounded bg-amber-500/15 text-amber-700 dark:text-amber-300 font-medium">
                                      이 위치 제외
                                    </span>
                                  )}
                                  {activeTargetTab && !isIncludedHere && !isExcludedHere && inSelected && (
                                    <span className="text-[10px] px-1.5 py-0.5 rounded bg-zinc-100 dark:bg-zinc-800 text-zinc-500">
                                      공통
                                    </span>
                                  )}
                                  {summary && summary.included.length > 0 && (
                                    <span className="text-[10px] px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-700 dark:text-emerald-300">
                                      포함: {summary.included.join(", ")}
                                    </span>
                                  )}
                                  {summary && summary.excluded.length > 0 && (
                                    <span className="text-[10px] px-1.5 py-0.5 rounded bg-amber-500/15 text-amber-700 dark:text-amber-300">
                                      제외: {summary.excluded.join(", ")}
                                    </span>
                                  )}
                                </div>
                                {(sk.problem || sk.description) && (
                                  <div className="text-[11px] text-zinc-500 dark:text-zinc-400 truncate mt-0.5">
                                    {sk.problem ? `켤 수 없음: ${sk.problem}` : sk.description}
                                  </div>
                                )}
                              </div>
                            );
                            if (!selectedDevice.online) {
                              return (
                                <div
                                  key={sk.id}
                                  className="w-full flex items-center justify-between gap-3 px-3.5 py-2.5 text-left"
                                >
                                  {rowBody}
                                  <span
                                    className={`inline-flex items-center gap-1.5 text-[11px] font-medium shrink-0 ${
                                      isOn
                                        ? "text-emerald-600/80 dark:text-emerald-400/80"
                                        : "text-zinc-400 dark:text-zinc-500"
                                    }`}
                                  >
                                    <span className={`w-1.5 h-1.5 rounded-full ${isOn ? "bg-emerald-500/80" : "bg-zinc-300 dark:bg-zinc-600"}`} />
                                    <span>{isOn ? "켜짐" : "꺼짐"}</span>
                                  </span>
                                </div>
                              );
                            }
                            const disabled = busy || (Boolean(sk.problem) && !isOn);
                            return (
                              <button
                                key={sk.id}
                                type="button"
                                role="switch"
                                aria-checked={isOn}
                                disabled={disabled}
                                onClick={() => handleToggleDeviceSkill(selectedDevice, sk.id, !isOn, activeTargetTab)}
                                className="w-full flex items-center justify-between gap-3 px-3.5 py-2.5 text-left transition-colors hover:bg-[var(--hover)] disabled:opacity-50 disabled:cursor-not-allowed focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-[var(--blue)]"
                              >
                                {rowBody}
                                <span className="inline-flex items-center gap-2 shrink-0">
                                  <span
                                    className={`text-[11px] font-medium ${
                                      isOn
                                        ? "text-emerald-600 dark:text-emerald-400"
                                        : "text-zinc-400 dark:text-zinc-500"
                                    }`}
                                  >
                                    {isOn ? "켜짐" : "꺼짐"}
                                  </span>
                                  <span
                                    aria-hidden="true"
                                    className={`relative inline-flex h-5 w-9 items-center rounded-full transition-colors ${
                                      isOn ? "bg-emerald-600" : "bg-zinc-300 dark:bg-zinc-700"
                                    }`}
                                  >
                                    <span
                                      className={`inline-block h-3.5 w-3.5 transform rounded-full bg-white shadow-sm transition-transform ${
                                        isOn ? "translate-x-[18px]" : "translate-x-1"
                                      }`}
                                    />
                                  </span>
                                </span>
                              </button>
                            );
                          })}
                        </div>
                      </div>
                    )}
                  </div>
                </div>
              )}

              {tempPeers.length > 0 && (
                <div className="space-y-2 pt-2">
                  <h4 className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">임시 연결</h4>
                  <div className="border border-[var(--border)] rounded-xl divide-y divide-[var(--border)] overflow-hidden">
                    {tempPeers.map((p) => (
                      <div key={p.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5">
                        <div className="flex flex-wrap items-center gap-2 min-w-0">
                          <span className="text-xs font-medium text-zinc-900 dark:text-zinc-100 truncate">{p.name}</span>
                          <span className="text-[11px] px-1.5 py-0.5 rounded bg-zinc-100 dark:bg-zinc-800 text-zinc-600 dark:text-zinc-300">
                            임시
                          </span>
                          <span className={`inline-flex items-center gap-1 text-[11px] ${p.online ? "text-emerald-600 dark:text-emerald-400" : "text-zinc-400"}`}>
                            <span className={`w-1.5 h-1.5 rounded-full ${p.online ? "bg-emerald-500" : "bg-zinc-400"}`} />
                            <span>{p.online ? "연결 중" : "오프라인"}</span>
                          </span>
                        </div>
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => setConfirmRevokePeer({ id: p.id, name: p.name })}
                          className="px-2.5 py-1 rounded-md text-xs font-medium text-red-600 dark:text-red-400 hover:bg-red-50 dark:hover:bg-red-500/10"
                        >
                          끊기
                        </button>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </>
          )}
        </div>
      </section>

      {confirmRemove && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4"
          onClick={() => {
            if (!busy) setConfirmRemove(null);
          }}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-labelledby="remove-host-title"
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-sm rounded-xl bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 shadow-2xl p-5 space-y-3"
          >
            <h2 id="remove-host-title" className="text-sm font-semibold">홈 연결 삭제</h2>
            <p className="text-xs text-zinc-600 dark:text-zinc-300 break-all">
              {confirmRemove.name} 연결을 목록에서 삭제합니다. 원격 홈의 문서는 유지됩니다.
            </p>
            <div className="flex justify-end gap-2 pt-1">
              <button
                ref={cancelRemoveRef}
                type="button"
                disabled={busy}
                onClick={() => setConfirmRemove(null)}
                className="px-3 py-1.5 rounded-lg text-xs font-medium text-zinc-600 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800"
              >
                취소
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={handleRemove}
                className="px-3 py-1.5 rounded-lg text-xs font-medium bg-red-600 hover:bg-red-700 text-white disabled:opacity-50"
              >
                삭제
              </button>
            </div>
          </div>
        </div>
      )}

      {confirmCopy && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4"
          onClick={() => {
            if (!busy) setConfirmCopy(null);
          }}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-labelledby="copy-skills-title"
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-sm rounded-xl bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 shadow-2xl p-5 space-y-3"
          >
            <h2 id="copy-skills-title" className="text-sm font-semibold">스킬 설정 덮어쓰기 복사</h2>
            <p className="text-xs text-zinc-600 dark:text-zinc-300 break-words">
              <span className="font-semibold text-zinc-900 dark:text-zinc-100">{confirmCopy.from.name}</span> →{" "}
              <span className="font-semibold text-zinc-900 dark:text-zinc-100">{confirmCopy.to.name}</span>
            </p>
            <div className="flex justify-end gap-2 pt-1">
              <button
                ref={cancelCopyRef}
                type="button"
                disabled={busy}
                onClick={() => setConfirmCopy(null)}
                className="px-3 py-1.5 rounded-lg text-xs font-medium text-zinc-600 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800"
              >
                취소
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => handleCopyDeviceSkills(confirmCopy.from, confirmCopy.to, false)}
                className="px-3 py-1.5 rounded-lg text-xs font-medium bg-[var(--blue)] text-white disabled:opacity-50"
              >
                {busy ? "적용 중" : "덮어쓰기 적용"}
              </button>
            </div>
          </div>
        </div>
      )}

      {confirmRevokePeer && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4"
          onClick={() => {
            if (!busy) setConfirmRevokePeer(null);
          }}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-labelledby="revoke-peer-title"
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-sm rounded-xl bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 shadow-2xl p-5 space-y-3"
          >
            <h2 id="revoke-peer-title" className="text-sm font-semibold">기기 연결 해지</h2>
            <p className="text-xs text-zinc-600 dark:text-zinc-300 break-words">
              {confirmRevokePeer.name} 기기의 접근 권한을 해지합니다.
            </p>
            <div className="flex justify-end gap-2 pt-1">
              <button
                ref={cancelRevokeRef}
                type="button"
                disabled={busy}
                onClick={() => setConfirmRevokePeer(null)}
                className="px-3 py-1.5 rounded-lg text-xs font-medium text-zinc-600 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800"
              >
                취소
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => handleRevokePeer(confirmRevokePeer.id)}
                className="px-3 py-1.5 rounded-lg text-xs font-medium bg-red-600 hover:bg-red-700 text-white disabled:opacity-50"
              >
                해지
              </button>
            </div>
          </div>
        </div>
      )}

      {pendingConflictAction && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4"
          onClick={() => {
            if (!busy) setPendingConflictAction(null);
          }}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-labelledby="device-conflict-title"
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-sm rounded-xl bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 shadow-2xl p-5 space-y-3"
          >
            <h2 id="device-conflict-title" className="text-sm font-semibold">로컬 파일 충돌</h2>
            <p className="text-xs text-zinc-600 dark:text-zinc-300">
              기존 항목을 백업한 뒤 덮어쓸까요?
            </p>
            <div className="max-h-32 overflow-y-auto text-[11px] font-mono text-zinc-500 space-y-1 break-all">
              {pendingConflictAction.conflicts.map((c) => (
                <div key={c}>{c}</div>
              ))}
            </div>
            <div className="flex justify-end gap-2 pt-1">
              <button
                ref={cancelConflictRef}
                type="button"
                disabled={busy}
                onClick={() => setPendingConflictAction(null)}
                className="px-3 py-1.5 rounded-lg text-xs font-medium text-zinc-600 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800"
              >
                취소
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => void pendingConflictAction.retry()}
                className="px-3 py-1.5 rounded-lg text-xs font-medium bg-[var(--blue)] text-white disabled:opacity-50"
              >
                백업 후 덮어쓰기
              </button>
            </div>
          </div>
        </div>
      )}

      {confirmSyncConflicts && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4"
          onClick={() => {
            if (!busy) setConfirmSyncConflicts(null);
          }}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-labelledby="sync-conflict-title"
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-sm rounded-xl bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 shadow-2xl p-5 space-y-3"
          >
            <h2 id="sync-conflict-title" className="text-sm font-semibold">스킬 덮어쓰기</h2>
            <p className="text-xs text-zinc-600 dark:text-zinc-300">
              기존 또는 수정된 항목을 백업한 뒤 동기화합니다.
            </p>
            <div className="max-h-32 overflow-y-auto text-[11px] font-mono text-zinc-500 space-y-1 break-all">
              {confirmSyncConflicts.map((c) => (
                <div key={c}>{c}</div>
              ))}
            </div>
            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                disabled={busy}
                onClick={() => setConfirmSyncConflicts(null)}
                className="px-3 py-1.5 rounded-lg text-xs font-medium text-zinc-600 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800"
              >
                취소
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => handleSyncSkills(true)}
                className="px-3 py-1.5 rounded-lg text-xs font-medium bg-[var(--blue)] text-white disabled:opacity-50"
              >
                덮어쓰기
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
