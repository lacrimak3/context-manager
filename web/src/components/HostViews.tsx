import React, { useCallback, useEffect, useRef, useState } from "react";
import {
  Check,
  Copy,
  KeyRound,
  RefreshCw,
  Server,
  Terminal,
  Trash2,
  X,
} from "lucide-react";
import { apiGet, apiPost } from "../api";
import type {
  HostPeersResponse,
  HostStatus,
  HostsResponse,
  PairingKeyResult,
  SSHHostEntry,
  SkillSyncResult,
  ToastTone,
} from "../types";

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
  onSelectHost: (hostId: string) => void;
  onOpenConnect: () => void;
  onHostsChanged: () => void;
  onToast: (msg: string, tone?: ToastTone) => void;
}> = ({ activeHost, onSelectHost, onOpenConnect, onHostsChanged, onToast }) => {
  const [hostsData, setHostsData] = useState<HostsResponse | null>(null);
  const [peersData, setPeersData] = useState<HostPeersResponse | null>(null);
  const [issuedKey, setIssuedKey] = useState<PairingKeyResult | null>(null);
  const [copied, setCopied] = useState(false);
  const [busy, setBusy] = useState(false);
  const [confirmRemove, setConfirmRemove] = useState<HostStatus | null>(null);
  const [confirmSyncConflicts, setConfirmSyncConflicts] = useState<string[] | null>(null);
  const cancelRemoveRef = useRef<HTMLButtonElement>(null);

  const loadAll = useCallback(async (targetHost: string) => {
    try {
      const [hRes, pRes] = await Promise.all([
        apiGet<HostsResponse>("hosts"),
        apiGet<HostPeersResponse>("host-peers", { host: targetHost }),
      ]);
      setHostsData(hRes);
      setPeersData(pRes);
    } catch (err) {
      onToast(err instanceof Error ? err.message : "홈 정보를 불러오지 못했습니다", "error");
    }
  }, [onToast]);

  useEffect(() => {
    setPeersData(null);
    setIssuedKey(null);
    setCopied(false);
    void loadAll(activeHost);
  }, [activeHost, loadAll]);

  useEffect(() => {
    if (!confirmRemove) return;
    setTimeout(() => cancelRemoveRef.current?.focus(), 0);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) setConfirmRemove(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [confirmRemove, busy]);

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

  const activeHostEntry = hostsData?.hosts.find((h) => h.id === activeHost);
  const isTemp = peersData?.share?.role === "temporary";
  const sharing = Boolean(peersData?.share?.sharing);

  return (
    <div className="max-w-3xl mx-auto px-4 sm:px-6 py-7 space-y-8">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-bold tracking-tight">홈·기기 관리</h1>
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            disabled={busy}
            onClick={() => handleSyncSkills(false)}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border border-[var(--border)] hover:bg-[var(--hover)]"
          >
            <RefreshCw className="w-3.5 h-3.5" />
            <span>이 기기에 스킬 동기화</span>
          </button>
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

              {peersData.peers.length === 0 ? (
                <div className="px-4 py-6 rounded-xl border border-[var(--border)] text-center text-xs text-zinc-400">
                  연결된 기기 없음
                </div>
              ) : (
                <div className="border border-[var(--border)] rounded-xl divide-y divide-[var(--border)] overflow-hidden">
                  {peersData.peers.map((p) => (
                    <div key={p.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                      <div className="flex flex-wrap items-center gap-2 min-w-0">
                        <span className="text-sm font-medium text-zinc-900 dark:text-zinc-100 truncate">{p.name}</span>
                        <span className="text-[11px] px-1.5 py-0.5 rounded bg-zinc-100 dark:bg-zinc-800 text-zinc-600 dark:text-zinc-300">
                          {p.role === "temporary" ? "임시" : "영구"}
                        </span>
                        <span className={`inline-flex items-center gap-1 text-[11px] ${p.online ? "text-emerald-600 dark:text-emerald-400" : "text-zinc-400"}`}>
                          <span className={`w-1.5 h-1.5 rounded-full ${p.online ? "bg-emerald-500" : "bg-zinc-400"}`} />
                          <span>{p.online ? "연결 중" : "오프라인"}</span>
                        </span>
                      </div>
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => handleRevokePeer(p.id)}
                        className="px-2.5 py-1 rounded-md text-xs font-medium text-red-600 dark:text-red-400 hover:bg-red-50 dark:hover:bg-red-500/10"
                      >
                        끊기
                      </button>
                    </div>
                  ))}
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
