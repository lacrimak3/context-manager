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
  Server,
} from "lucide-react";
import { apiGet, apiPost } from "../api";
import { appPath } from "../base";
import type {
  DeviceInfo,
  DeviceSkillApplyResult,
  DeviceSkillsConfig,
  DevicesResponse,
  PairingTicket,
  SkillInfo,
  SkillSource,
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

function formatTimestamp(raw?: string): string {
  if (!raw) return "";
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return raw;
  return d.toLocaleString("ko-KR", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function serverConnectOrigin(): string {
  const base = appPath().replace(/\/+$/, "");
  return `${window.location.origin}${base}`;
}

export const DevicesView: React.FC<{
  selectedDeviceId?: string;
  refreshTick?: number;
  onSelectDevice?: (deviceId: string) => void;
  onToast: (msg: string, tone?: ToastTone) => void;
}> = ({
  selectedDeviceId = "",
  refreshTick = 0,
  onSelectDevice,
  onToast,
}) => {
  const [devicesData, setDevicesData] = useState<DevicesResponse | null>(null);
  const [issuedTicket, setIssuedTicket] = useState<PairingTicket | null>(null);
  const [copiedField, setCopiedField] = useState<"" | "code" | "cmd">("");
  const [busy, setBusy] = useState(false);
  const [activeDeviceId, setActiveDeviceId] = useState<string>(selectedDeviceId);
  const [activeTargetTab, setActiveTargetTab] = useState<string>("");
  const [skillFolderKey, setSkillFolderKey] = useState<string>("");
  const [copySourceId, setCopySourceId] = useState<string>("");
  const [loadError, setLoadError] = useState<string>("");
  const [confirmRevokePeer, setConfirmRevokePeer] = useState<{ id: string; name: string } | null>(null);
  const [confirmCopy, setConfirmCopy] = useState<{ from: DeviceInfo; to: DeviceInfo } | null>(null);
  const closeTicketRef = useRef<HTMLButtonElement>(null);
  const cancelCopyRef = useRef<HTMLButtonElement>(null);
  const cancelRevokeRef = useRef<HTMLButtonElement>(null);
  const triggerTicketRef = useRef<HTMLButtonElement>(null);
  const loadSeqRef = useRef(0);

  const loadAll = useCallback(async () => {
    const seq = ++loadSeqRef.current;
    try {
      const data = await apiGet<DevicesResponse>("devices");
      if (seq !== loadSeqRef.current) return;
      setDevicesData(data);
      setLoadError("");
    } catch (err) {
      if (seq !== loadSeqRef.current) return;
      setLoadError(err instanceof Error ? err.message : "기기 정보를 불러오지 못했습니다");
    }
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  useEffect(() => {
    if (refreshTick <= 0) return;
    void loadAll();
  }, [refreshTick, loadAll]);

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
    const baseKeys = devicesData?.default_targets?.length ? devicesData.default_targets : STANDARD_TARGETS;
    const keys = [...baseKeys];
    const seen = new Set(keys);
    if (selectedDevice?.skills?.targets) {
      for (const tk of Object.keys(selectedDevice.skills.targets).sort()) {
        if (!seen.has(tk)) {
          seen.add(tk);
          keys.push(tk);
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
    if (!issuedTicket) return;
    setTimeout(() => closeTicketRef.current?.focus(), 0);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) {
        setIssuedTicket(null);
        setTimeout(() => triggerTicketRef.current?.focus(), 0);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [issuedTicket, busy]);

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

  const selectDevice = (id: string) => {
    setActiveDeviceId(id);
    setActiveTargetTab("");
    onSelectDevice?.(id);
  };

  const handleIssueTicket = async () => {
    setBusy(true);
    try {
      const res = await apiPost<PairingTicket>("pair/tickets", {});
      setIssuedTicket(res);
      setCopiedField("");
    } catch (err) {
      onToast(err instanceof Error ? err.message : "페어링 코드 발급 실패", "error");
    } finally {
      setBusy(false);
    }
  };

  const copyText = async (text: string, field: "code" | "cmd") => {
    try {
      await navigator.clipboard.writeText(text);
      setCopiedField(field);
      setTimeout(() => setCopiedField((cur) => (cur === field ? "" : cur)), 1800);
    } catch {
      onToast("클립보드 복사 실패", "error");
    }
  };

  const handleRevokePeer = async (deviceId: string) => {
    setBusy(true);
    try {
      await apiPost("peers/revoke", { device_id: deviceId });
      setConfirmRevokePeer(null);
      if (activeDeviceId === deviceId) {
        setActiveDeviceId("host");
        onSelectDevice?.("host");
      }
      await loadAll();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "기기 연결 해제 실패", "error");
    } finally {
      setBusy(false);
    }
  };

  const handleToggleDeviceSkill = async (device: DeviceInfo, skillId: string, on: boolean, target: string) => {
    setBusy(true);
    try {
      await apiPost<DeviceSkillApplyResult>("devices/skills/toggle", {
        device_id: device.id,
        patterns: [skillId],
        target,
        on,
      });
      await loadAll();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "스킬 설정 저장 실패", "error");
    } finally {
      setBusy(false);
    }
  };

  const handleCopyDeviceSkills = async (from: DeviceInfo, to: DeviceInfo) => {
    setBusy(true);
    try {
      await apiPost<DeviceSkillApplyResult>("devices/skills/copy", {
        from_device_id: from.id,
        to_device_id: to.id,
      });
      setConfirmCopy(null);
      await loadAll();
    } catch (err) {
      setConfirmCopy(null);
      onToast(err instanceof Error ? err.message : "스킬 설정 복사 실패", "error");
    } finally {
      setBusy(false);
    }
  };

  const closeTicketModal = () => {
    if (busy) return;
    setIssuedTicket(null);
    setTimeout(() => triggerTicketRef.current?.focus(), 0);
  };

  const catalogSources = devicesData?.catalog || [];
  const skillTree = useMemo(() => buildSkillFolderTree(catalogSources), [catalogSources]);
  const folderTrail = useMemo(() => findFolderTrail(skillTree, skillFolderKey), [skillTree, skillFolderKey]);
  const currentFolder = folderTrail[folderTrail.length - 1];
  const connectCommand = issuedTicket ? `ctm connect ${serverConnectOrigin()} --pair ${issuedTicket.code}` : "";

  return (
    <div className="max-w-3xl mx-auto px-4 sm:px-6 py-7 space-y-8">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-bold tracking-tight">기기 관리</h1>
        <button
          ref={triggerTicketRef}
          type="button"
          disabled={busy}
          onClick={handleIssueTicket}
          className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-semibold bg-[var(--blue)] text-white hover:opacity-90 disabled:opacity-50"
        >
          <KeyRound className="w-3.5 h-3.5" />
          <span>페어링 코드 발급</span>
        </button>
      </div>

      <section className="space-y-3">
        <h2 className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">연결된 기기</h2>
        {!devicesData ? (
          loadError ? (
            <div
              role="alert"
              className="flex items-start gap-2 px-3 py-2.5 rounded-lg bg-red-50 dark:bg-red-950/50 border border-red-200 dark:border-red-900 text-xs text-red-700 dark:text-red-300"
            >
              <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
              <span className="break-words">{loadError}</span>
            </div>
          ) : (
            <div className="text-xs text-zinc-400">불러오는 중</div>
          )
        ) : devices.length === 0 ? (
          <div className="px-4 py-6 rounded-xl border border-[var(--border)] text-center text-xs text-zinc-400">
            등록된 기기 없음
          </div>
        ) : (
          <div className="border border-[var(--border)] rounded-xl divide-y divide-[var(--border)] overflow-hidden">
            {devices.map((dev) => {
              const selected = selectedDevice?.id === dev.id;
              const activeCount = countActiveSkills(dev.skills);
              const syncText = dev.last_synced_at ? `마지막 동기화 ${formatTimestamp(dev.last_synced_at)}` : "동기화 전";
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
                      <Server className="w-4 h-4 shrink-0 text-zinc-500 dark:text-zinc-300" />
                    ) : (
                      <Laptop className="w-4 h-4 shrink-0 text-zinc-500 dark:text-zinc-300" />
                    )}
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-2 min-w-0">
                        <span className="text-sm font-medium truncate text-zinc-900 dark:text-zinc-100">
                          {dev.name}
                        </span>
                        <span className="text-[11px] px-1.5 py-0.5 rounded bg-zinc-100 dark:bg-zinc-800 text-zinc-600 dark:text-zinc-300">
                          {dev.kind === "host" ? "호스트" : "기기"}
                        </span>
                        {dev.self && (
                          <span className="text-[11px] px-1.5 py-0.5 rounded bg-indigo-500/15 text-indigo-700 dark:text-indigo-300 font-medium">
                            이 기기
                          </span>
                        )}
                      </div>
                      <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px] text-zinc-500 dark:text-zinc-400 mt-0.5">
                        <span>{syncText}</span>
                        {dev.last_seen_at && <span>· 최근 접속 {formatTimestamp(dev.last_seen_at)}</span>}
                      </div>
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
      </section>

      {selectedDevice && (
        <section className="rounded-xl border border-[var(--border)] p-4 sm:p-5 space-y-5 bg-white/60 dark:bg-zinc-900/60">
          <div className="flex flex-wrap items-center justify-between gap-2 pb-3 border-b border-[var(--border)]">
            <div className="flex flex-wrap items-center gap-2 min-w-0">
              <h3 className="text-sm font-semibold truncate text-zinc-900 dark:text-zinc-100">
                {selectedDevice.name} 설정
              </h3>
              <span className="text-[11px] px-1.5 py-0.5 rounded bg-zinc-100 dark:bg-zinc-800 text-zinc-600 dark:text-zinc-300">
                {selectedDevice.kind === "host" ? "호스트" : "기기"}
              </span>
              <span className="text-[11px] text-zinc-500 dark:text-zinc-400">
                {selectedDevice.last_synced_at
                  ? `마지막 동기화 ${formatTimestamp(selectedDevice.last_synced_at)}`
                  : "동기화 전"}
              </span>
            </div>
            {selectedDevice.kind === "peer" && (
              <button
                type="button"
                disabled={busy}
                onClick={() => setConfirmRevokePeer({ id: selectedDevice.id, name: selectedDevice.name })}
                className="px-2.5 py-1 rounded-md text-xs font-medium text-red-600 dark:text-red-400 border border-red-200 dark:border-red-500/30 hover:bg-red-50 dark:hover:bg-red-500/10 disabled:opacity-50"
              >
                연결 해제
              </button>
            )}
          </div>

          <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <h4 className="text-xs font-semibold uppercase tracking-wider text-zinc-500 dark:text-zinc-400">
                기기별 스킬 선택
              </h4>
              {copyCandidates.length > 0 && (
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
                        {cand.name} (스킬 {countActiveSkills(cand.skills)})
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
                    설정 복사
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
                    const disabled = busy || (Boolean(sk.problem) && !isOn);
                    return (
                      <button
                        key={sk.id}
                        type="button"
                        role="switch"
                        aria-checked={isOn}
                        disabled={disabled}
                        onClick={() => handleToggleDeviceSkill(selectedDevice, sk.id, !isOn, activeTargetTab)}
                        className="w-full flex items-center justify-between gap-3 px-3.5 py-2.5 text-left transition-colors hover:bg-[var(--hover)] disabled:opacity-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-[var(--blue)]"
                      >
                        <div className="min-w-0 flex-1">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span className="text-xs font-medium truncate text-zinc-900 dark:text-zinc-100">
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
                        <span
                          className={`inline-flex items-center gap-1.5 text-xs font-medium shrink-0 ${
                            isOn
                              ? "text-emerald-600 dark:text-emerald-400"
                              : "text-zinc-400 dark:text-zinc-500"
                          }`}
                        >
                          <span className={`w-1.5 h-1.5 rounded-full ${isOn ? "bg-emerald-500" : "bg-zinc-300 dark:bg-zinc-600"}`} />
                          <span>{isOn ? "켜짐" : "꺼짐"}</span>
                        </span>
                      </button>
                    );
                  })}
                </div>
              </div>
            )}
          </div>
        </section>
      )}

      {issuedTicket && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4"
          onClick={closeTicketModal}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-labelledby="pair-ticket-title"
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-md rounded-xl bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 shadow-2xl p-5 space-y-3.5"
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2 id="pair-ticket-title" className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">
                일회용 페어링 코드
              </h2>
              <span className="text-[11px] text-zinc-500 dark:text-zinc-400">
                만료 {formatTimestamp(issuedTicket.expires_at)}
              </span>
            </div>
            <div className="flex items-center justify-between gap-2 px-3 py-2 rounded-lg bg-zinc-50 dark:bg-zinc-950 border border-[var(--border)]">
              <code className="text-xs font-mono break-all select-all text-zinc-900 dark:text-zinc-100">
                {issuedTicket.code}
              </code>
              <button
                type="button"
                onClick={() => copyText(issuedTicket.code, "code")}
                className="inline-flex items-center gap-1 text-xs font-medium text-zinc-700 dark:text-zinc-200 hover:underline shrink-0"
              >
                {copiedField === "code" ? <Check className="w-3.5 h-3.5 text-emerald-500" /> : <Copy className="w-3.5 h-3.5" />}
                <span>{copiedField === "code" ? "복사됨" : "코드 복사"}</span>
              </button>
            </div>
            <div className="flex items-center justify-between gap-2 px-3 py-2 rounded-lg bg-zinc-50 dark:bg-zinc-950 border border-[var(--border)]">
              <code className="text-[11px] font-mono break-all select-all text-zinc-700 dark:text-zinc-300">
                {connectCommand}
              </code>
              <button
                type="button"
                onClick={() => copyText(connectCommand, "cmd")}
                className="inline-flex items-center gap-1 text-xs font-medium text-zinc-700 dark:text-zinc-200 hover:underline shrink-0"
              >
                {copiedField === "cmd" ? <Check className="w-3.5 h-3.5 text-emerald-500" /> : <Copy className="w-3.5 h-3.5" />}
                <span>{copiedField === "cmd" ? "복사됨" : "명령 복사"}</span>
              </button>
            </div>
            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                disabled={busy}
                onClick={handleIssueTicket}
                className="px-3 py-1.5 rounded-lg text-xs font-medium border border-[var(--border)] text-zinc-700 dark:text-zinc-200 hover:bg-zinc-100 dark:hover:bg-zinc-800 disabled:opacity-50"
              >
                재발급
              </button>
              <button
                ref={closeTicketRef}
                type="button"
                disabled={busy}
                onClick={closeTicketModal}
                className="px-3 py-1.5 rounded-lg text-xs font-medium bg-[var(--blue)] text-white hover:opacity-90 disabled:opacity-50"
              >
                닫기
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
            <h2 id="copy-skills-title" className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">
              스킬 설정 복사
            </h2>
            <p className="text-xs text-zinc-600 dark:text-zinc-300">
              <span className="font-medium text-zinc-900 dark:text-zinc-100">{confirmCopy.from.name}</span>의 스킬 설정으로{" "}
              <span className="font-medium text-zinc-900 dark:text-zinc-100">{confirmCopy.to.name}</span>의 현재 설정을 덮어씁니다.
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
                onClick={() => handleCopyDeviceSkills(confirmCopy.from, confirmCopy.to)}
                className="px-3 py-1.5 rounded-lg text-xs font-medium bg-[var(--blue)] text-white disabled:opacity-50"
              >
                {busy ? "복사 중" : "복사"}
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
            <h2 id="revoke-peer-title" className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">
              기기 연결 해제
            </h2>
            <p className="text-xs text-zinc-600 dark:text-zinc-300">
              <span className="font-medium text-zinc-900 dark:text-zinc-100">{confirmRevokePeer.name}</span>의 연결을 해제합니다.
              해당 기기의 인증 토큰과 세션이 즉시 만료됩니다.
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
                {busy ? "해제 중" : "연결 해제"}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
