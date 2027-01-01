import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowLeft,
  Check,
  ChevronRight,
  FileText,
  Folder,
  Layers,
  Plus,
  RotateCcw,
} from "lucide-react";
import { ApiError, apiGet, apiPost } from "../api";
import type { AttentionData, DeviceInfo, DevicesResponse, GuideDoc, HelpData, HelpPage, OverviewSpace, SkillBrowseData, SkillSyncResult, ToastTone } from "../types";
import { formatSyncSummary, isSkillActiveAnywhere, skillTargetSummary } from "./HostViews";
import { deviceHref, docHref, skillHref, spaceHref, spaClick } from "../nav";
import { DiffView } from "./DiffView";
import { useMermaid } from "../mermaid";
import { findPlugin, getPlugins } from "../plugins/registry";
import type { PluginHelpItem } from "../plugins/types";

export const OverviewView: React.FC<{
  spaces: OverviewSpace[];
  onSelectSpace: (id: string) => void;
  onSelectDoc: (path: string) => void;
}> = ({ spaces, onSelectSpace, onSelectDoc }) => {
  return (
    <div className="max-w-3xl mx-auto px-6 py-7">
      <div className="flex items-center justify-between gap-3 mb-4">
        <h1 className="text-2xl font-bold tracking-tight">문서</h1>
        <div className="flex items-center gap-1">
          <a
            href={docHref("knowledge/index.md")}
            onClick={spaClick(() => onSelectDoc("knowledge/index.md"))}
            className="px-2.5 py-1.5 rounded-lg text-[13px] font-semibold text-[var(--secondary)] hover:bg-[var(--hover)] hover:text-[var(--text)]"
          >
            목차
          </a>
        </div>
      </div>

      <div className="border-t border-[var(--border)] divide-y divide-[var(--border)]">
        {spaces.map((sp) => {
          const typeEntries = Object.entries(sp.by_type || {}).sort(([a], [b]) => a.localeCompare(b));
          return (
            <a
              key={sp.id}
              href={spaceHref(sp.id)}
              onClick={spaClick(() => onSelectSpace(sp.id))}
              className="w-full flex items-center gap-3 py-3.5 px-2 hover:bg-[var(--hover)] rounded-lg text-left transition-colors"
            >
              <Folder className="w-5 h-5 text-[var(--tertiary)] shrink-0" />
              <div className="flex-1 min-w-0">
                <div className="flex items-center gap-2">
                  <span className="text-[15px] font-semibold truncate">{sp.id}</span>
                  {sp.attention > 0 && (
                    <span className="text-[11px] px-1.5 py-0.5 rounded-full bg-amber-500/15 text-amber-700 dark:text-amber-300 font-semibold tabular-nums">
                      확인 {sp.attention}
                    </span>
                  )}
                </div>
                <div className="flex flex-wrap items-center gap-3 text-xs text-[var(--tertiary)] tabular-nums mt-0.5">
                  <span>문서 {sp.docs}</span>
                  {typeEntries.map(([t, n]) => (
                    <span key={t}>
                      {t} {n}
                    </span>
                  ))}
                </div>
              </div>
              <ChevronRight className="w-4 h-4 text-[var(--tertiary)] shrink-0" />
            </a>
          );
        })}
      </div>
    </div>
  );
};

export const AttentionView: React.FC<{
  refreshTick: number;
  onSelectDoc: (path: string) => void;
  onRefresh: () => void;
  onToast: (msg: string, tone?: ToastTone) => void;
}> = ({ refreshTick, onSelectDoc, onRefresh, onToast }) => {
  const [data, setData] = useState<AttentionData | null>(null);
  const [loading, setLoading] = useState(true);
  const [selectedCommit, setSelectedCommit] = useState<string>("");
  const [commitDiff, setCommitDiff] = useState<string>("");

  const load = async (silent = false) => {
    if (!silent) setLoading(true);
    try {
      const res = await apiGet<AttentionData>("attention");
      setData(res);
    } catch (err) {
      onToast(err instanceof Error ? err.message : "확인 목록을 불러올 수 없습니다", "error");
    } finally {
      if (!silent) setLoading(false);
    }
  };

  useEffect(() => {
    void load(refreshTick > 0);
  }, [refreshTick]);

  const verifyOne = async (path: string) => {
    try {
      await apiPost("doc-verify", { path, by: "human" });
      onToast("확인 표시했습니다");
      await load();
      onRefresh();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "확인 표시에 실패했습니다", "error");
    }
  };

  const openDiff = async (id: string) => {
    if (selectedCommit === id) {
      setSelectedCommit("");
      setCommitDiff("");
      return;
    }
    try {
      setSelectedCommit(id);
      const res = await apiGet<{ diff: string }>("history-diff", { id });
      setCommitDiff(res.diff || "");
    } catch (err) {
      onToast(err instanceof Error ? err.message : "변경 내용을 불러올 수 없습니다", "error");
    }
  };

  const revert = async (id: string) => {
    if (!window.confirm("이 커밋을 되돌릴까요?")) return;
    try {
      await apiPost("history-revert", { id });
      onToast("되돌렸습니다");
      setSelectedCommit("");
      await load();
      onRefresh();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "되돌리기에 실패했습니다", "error");
    }
  };

  if (loading && !data) {
    return <div className="p-8 text-sm text-[var(--tertiary)]">불러오는 중</div>;
  }

  return (
    <div className="max-w-3xl mx-auto px-6 py-7 space-y-8">
      <div className="flex items-baseline gap-2">
        <h1 className="text-2xl font-bold tracking-tight">확인</h1>
        <span className="text-xs text-[var(--tertiary)] tabular-nums">{data?.items.length || 0}</span>
      </div>

      <section>
        {!data || data.items.length === 0 ? (
          <div className="py-10 text-center text-sm text-[var(--secondary)] border-t border-[var(--border)]">
            확인 필요한 항목 없음
          </div>
        ) : (
          <div className="border-t border-[var(--border)] divide-y divide-[var(--border)]">
            {data.items.map((item) => (
              <div key={item.path} className="flex items-center justify-between gap-3 py-3 px-1">
                <a
                  href={docHref(item.path)}
                  onClick={spaClick(() => onSelectDoc(item.path))}
                  className="text-left min-w-0 flex-1"
                >
                  <div className="flex items-center gap-2">
                    <span className="text-[14px] font-medium truncate hover:text-[var(--blue)]">
                      {item.title}
                    </span>
                    <span className="text-xs text-[var(--tertiary)]">{item.space}</span>
                    {item.demoted && <span className="text-xs text-amber-600 dark:text-amber-400">재확인</span>}
                  </div>
                  <div className="text-xs font-mono text-[var(--tertiary)] truncate mt-0.5">{item.path}</div>
                </a>
                <button
                  type="button"
                  onClick={() => verifyOne(item.path)}
                  className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg text-xs font-semibold text-[var(--secondary)] hover:bg-[var(--hover)] hover:text-[var(--text)] shrink-0"
                >
                  <Check className="w-3.5 h-3.5" />
                  <span>확인</span>
                </button>
              </div>
            ))}
          </div>
        )}
      </section>

      {data && data.skills && data.skills.length > 0 && (
        <section>
          <h2 className="text-sm font-semibold mb-2">스킬 업데이트 ({data.skills.length})</h2>
          <div className="border-t border-[var(--border)] divide-y divide-[var(--border)]">
            {data.skills.map((sk) => (
              <div key={sk.source} className="py-2.5 px-1 text-xs">
                <div className="font-medium">{sk.source}</div>
                {sk.summary && <div className="text-[var(--tertiary)] mt-0.5">{sk.summary}</div>}
              </div>
            ))}
          </div>
        </section>
      )}

      {data && data.issues.length > 0 && (
        <section>
          <h2 className="text-sm font-semibold mb-2">문서 검사 ({data.issues.length})</h2>
          <div className="border-t border-[var(--border)] divide-y divide-[var(--border)]">
            {data.issues.map((iss, idx) => (
              <a
                key={`${iss.path}-${iss.code}-${idx}`}
                href={docHref(iss.path)}
                onClick={spaClick(() => onSelectDoc(iss.path))}
                className="w-full text-left py-2.5 px-1 hover:bg-[var(--hover)] rounded-lg flex items-start gap-2.5"
              >
                <span
                  className={`text-[11px] font-semibold mt-0.5 shrink-0 ${
                    iss.severity === "error" ? "text-[var(--danger)]" : "text-amber-600 dark:text-amber-400"
                  }`}
                >
                  {iss.severity}
                </span>
                <div className="min-w-0 flex-1">
                  <div className="text-xs font-medium">{iss.message}</div>
                  <div className="text-[11px] font-mono text-[var(--tertiary)] truncate mt-0.5">{iss.path}</div>
                </div>
              </a>
            ))}
          </div>
        </section>
      )}

      {data && data.history.length > 0 && (
        <section>
          <h2 className="text-sm font-semibold mb-2">최근 변경</h2>
          <div className="border-t border-[var(--border)] divide-y divide-[var(--border)]">
            {data.history.map((entry) => (
              <div key={entry.id} className="py-2.5 px-1">
                <div className="flex items-center justify-between gap-3">
                  <button type="button" onClick={() => openDiff(entry.id)} className="text-left min-w-0 flex-1">
                    <div className="text-[13px] font-medium truncate hover:text-[var(--blue)]">{entry.subject}</div>
                    <div className="text-[11px] text-[var(--tertiary)] mt-0.5">
                      {new Date(entry.at * 1000).toLocaleString("ko-KR")} ·{" "}
                      <span className="font-mono">{entry.id.slice(0, 7)}</span>
                    </div>
                  </button>
                  <button
                    type="button"
                    onClick={() => revert(entry.id)}
                    className="inline-flex items-center gap-1 px-2 py-1 rounded-lg text-xs text-[var(--secondary)] hover:bg-[var(--hover)]"
                  >
                    <RotateCcw className="w-3 h-3" />
                    <span>되돌리기</span>
                  </button>
                </div>
                {selectedCommit === entry.id && (
                  <div className="mt-2.5">
                    <DiffView diffText={commitDiff} maxHeightClass="max-h-96 overflow-y-auto" />
                  </div>
                )}
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  );
};

function skillSourceRoot(p: string): string {
  if (!p || p === "skills") return "";
  if (p === "skills/own" || p.startsWith("skills/own/")) return "skills/own";
  const parts = p.split("/");
  if (parts.length >= 3 && parts[0] === "skills" && parts[1] === "vendor") {
    return parts.slice(0, 3).join("/");
  }
  return "";
}

function skillParentPath(p: string): string {
  if (!p || p === "skills" || p === skillSourceRoot(p)) return "";
  const idx = p.lastIndexOf("/");
  return idx > 0 ? p.slice(0, idx) : "";
}

function activeDevicesForSkill(devices: DeviceInfo[], skillId: string): DeviceInfo[] {
  return devices.filter((dev) => dev.skills && isSkillActiveAnywhere(dev.skills, skillId));
}

function selfSkillStatus(devices: DeviceInfo[], skillId: string, fallbackEnabled: boolean): {
  label: string;
  active: boolean;
  partial: boolean;
  included: string[];
  excluded: string[];
} {
  const selfDev = devices.find((d) => d.self);
  if (!selfDev) {
    return {
      label: fallbackEnabled ? "켜짐" : "꺼짐",
      active: fallbackEnabled,
      partial: false,
      included: [],
      excluded: [],
    };
  }
  const { included, excluded } = skillTargetSummary(selfDev.skills, skillId);
  const active = isSkillActiveAnywhere(selfDev.skills, skillId);
  const hasOverrides = included.length > 0 || excluded.length > 0;
  if (!active) {
    return { label: "꺼짐", active: false, partial: false, included, excluded };
  }
  if (hasOverrides) {
    return { label: "일부 켜짐", active: true, partial: true, included, excluded };
  }
  return { label: "켜짐", active: true, partial: false, included, excluded };
}

export const SkillsView: React.FC<{
  activeHost?: string;
  activeSpace: string;
  browsePath: string;
  filePath: string;
  refreshTick: number;
  onNavigate: (skillPath: string, filePath?: string) => void;
  onOpenDeviceSettings?: (deviceId?: string) => void;
  onToast: (msg: string, tone?: ToastTone) => void;
}> = ({ activeHost = "", activeSpace, browsePath, filePath, refreshTick, onNavigate, onOpenDeviceSettings, onToast }) => {
  const [data, setData] = useState<SkillBrowseData | null>(null);
  const [devices, setDevices] = useState<DeviceInfo[]>([]);
  const [isTemp, setIsTemp] = useState(false);
  const [fileView, setFileView] = useState<{ path: string; name: string; html?: string; content: string } | null>(null);
  const [addUrl, setAddUrl] = useState("");
  const [showAdd, setShowAdd] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [syncConflicts, setSyncConflicts] = useState<string[] | null>(null);
  const [toggleConflict, setToggleConflict] = useState<{ id: string; on: boolean; conflicts: string[] } | null>(null);
  const skillProseRef = useRef<HTMLDivElement>(null);

  const load = async (p: string) => {
    try {
      const devRes = await apiGet<DevicesResponse>("devices").catch(() => null);
      if (devRes?.role === "temporary") {
        setIsTemp(true);
        setDevices([]);
        setData(null);
        return;
      }
      const res = await apiGet<SkillBrowseData>("skill-browse", { path: p });
      setData(res);
      setDevices(devRes?.devices || []);
      setIsTemp(false);
    } catch (err) {
      if (err instanceof ApiError && err.code === "forbidden") {
        setIsTemp(true);
        setDevices([]);
        setData(null);
        return;
      }
      onToast(err instanceof Error ? err.message : "스킬을 불러올 수 없습니다", "error");
    }
  };

  useEffect(() => {
    let cancelled = false;
    if (filePath) {
      apiGet<{ path: string; name: string; html?: string; content: string }>("skill-file", { path: filePath })
        .then((res) => {
          if (!cancelled) {
            setIsTemp(false);
            setFileView(res);
          }
        })
        .catch((err) => {
          if (cancelled) return;
          if (err instanceof ApiError && err.code === "forbidden") {
            setIsTemp(true);
            setFileView(null);
            return;
          }
          onToast(err instanceof Error ? err.message : "파일을 열 수 없습니다", "error");
        });
      return () => {
        cancelled = true;
      };
    }
    setFileView(null);
    apiGet<DevicesResponse>("devices")
      .catch(() => null)
      .then(async (devRes) => {
        if (cancelled) return;
        if (devRes?.role === "temporary") {
          setIsTemp(true);
          setDevices([]);
          setData(null);
          return;
        }
        const res = await apiGet<SkillBrowseData>("skill-browse", { path: browsePath });
        if (!cancelled) {
          setData(res);
          setDevices(devRes?.devices || []);
          setIsTemp(false);
        }
      })
      .catch((err) => {
        if (cancelled) return;
        if (err instanceof ApiError && err.code === "forbidden") {
          setIsTemp(true);
          setDevices([]);
          setData(null);
          return;
        }
        onToast(err instanceof Error ? err.message : "스킬을 불러올 수 없습니다", "error");
      });
    return () => {
      cancelled = true;
    };
  }, [activeHost, browsePath, filePath, refreshTick, onToast]);

  useMermaid(skillProseRef, [fileView?.html, filePath]);

  const toggleSkill = async (id: string, on: boolean, replace = false) => {
    try {
      await apiPost("skill-set", { ids: [id], on, replace });
      setToggleConflict(null);
      onToast(on ? "스킬을 켰습니다" : "스킬을 껐습니다");
      await load(browsePath);
    } catch (err) {
      if (err instanceof ApiError && err.code === "conflict" && err.conflicts && err.conflicts.length > 0 && !replace) {
        setToggleConflict({ id, on, conflicts: err.conflicts });
        return;
      }
      onToast(err instanceof Error ? err.message : "변경에 실패했습니다", "error");
    }
  };

  const handleAddBundle = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!addUrl.trim()) return;
    try {
      await apiPost("skill-add", { url: addUrl.trim() });
      setAddUrl("");
      setShowAdd(false);
      onToast("스킬 묶음을 받았습니다");
      await load(browsePath);
    } catch (err) {
      onToast(err instanceof Error ? err.message : "스킬 추가 실패", "error");
    }
  };

  const handleSync = async (replace: boolean) => {
    setSyncing(true);
    try {
      const res = await apiPost<SkillSyncResult>("skill-sync", { replace });
      setSyncConflicts(null);
      if (res.conflicts.length > 0 && !replace) {
        setSyncConflicts(res.conflicts);
        return;
      }
      onToast(`스킬 동기화: ${formatSyncSummary(res)}`);
    } catch (err) {
      onToast(err instanceof Error ? err.message : "스킬 동기화 실패", "error");
    } finally {
      setSyncing(false);
    }
  };

  const backPath = filePath ? (browsePath || skillParentPath(filePath)) : skillParentPath(browsePath);
  const showBack = Boolean(browsePath || filePath);

  return (
    <div className="max-w-3xl mx-auto px-6 py-7">
      <div className="flex flex-wrap items-center justify-between gap-3 mb-4">
        <div className="flex items-center gap-2 min-w-0">
          {showBack && (
            <a
              href={skillHref(backPath, activeSpace)}
              onClick={spaClick(() => onNavigate(backPath))}
              aria-label="상위 폴더로 이동"
              className="p-1.5 rounded-lg hover:bg-[var(--hover)]"
            >
              <ArrowLeft className="w-4 h-4" />
            </a>
          )}
          <div className="min-w-0">
            <h1 className="text-2xl font-bold tracking-tight">스킬</h1>
            {(filePath || browsePath) && (
              <p className="text-xs font-mono text-[var(--tertiary)] truncate">{filePath || browsePath}</p>
            )}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {devices.length > 0 && (
            <a
              href={deviceHref()}
              onClick={spaClick(() => onOpenDeviceSettings?.())}
              className="inline-flex items-center gap-1 px-3 py-1.5 rounded-lg text-[13px] font-medium border border-[var(--border)] hover:bg-[var(--hover)]"
            >
              <span>기기별 관리</span>
            </a>
          )}
          {!isTemp && (
            <button
              type="button"
              disabled={syncing}
              onClick={() => handleSync(false)}
              className="inline-flex items-center gap-1 px-3 py-1.5 rounded-lg text-[13px] font-medium border border-[var(--border)] hover:bg-[var(--hover)] disabled:opacity-50"
            >
              <span>{syncing ? "동기화 중" : "이 기기에 동기화"}</span>
            </button>
          )}
          {!isTemp && (
            <button
              type="button"
              onClick={() => setShowAdd((v) => !v)}
              className="inline-flex items-center gap-1 px-3 py-1.5 rounded-lg text-[13px] font-semibold bg-[var(--blue)] text-white hover:opacity-90"
            >
              <Plus className="w-3.5 h-3.5" />
              <span>묶음 받기</span>
            </button>
          )}
        </div>
      </div>

      {syncConflicts && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4" onClick={() => setSyncConflicts(null)}>
          <div
            role="dialog"
            aria-modal="true"
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-sm rounded-xl bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 shadow-2xl p-5 space-y-3"
          >
            <h2 className="text-sm font-semibold">스킬 덮어쓰기</h2>
            <p className="text-xs text-zinc-600 dark:text-zinc-300">기존 또는 수정된 항목을 백업한 뒤 동기화합니다.</p>
            <div className="max-h-32 overflow-y-auto text-[11px] font-mono text-zinc-500 space-y-1 break-all">
              {syncConflicts.map((c) => (
                <div key={c}>{c}</div>
              ))}
            </div>
            <div className="flex justify-end gap-2 pt-1">
              <button type="button" onClick={() => setSyncConflicts(null)} className="px-3 py-1.5 rounded-lg text-xs font-medium text-zinc-600 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800">
                취소
              </button>
              <button type="button" disabled={syncing} onClick={() => handleSync(true)} className="px-3 py-1.5 rounded-lg text-xs font-medium bg-[var(--blue)] text-white disabled:opacity-50">
                덮어쓰기
              </button>
            </div>
          </div>
        </div>
      )}

      {toggleConflict && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4" onClick={() => setToggleConflict(null)}>
          <div
            role="dialog"
            aria-modal="true"
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-sm rounded-xl bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 shadow-2xl p-5 space-y-3"
          >
            <h2 className="text-sm font-semibold">로컬 파일 충돌</h2>
            <p className="text-xs text-zinc-600 dark:text-zinc-300">기존 항목을 백업한 뒤 덮어쓸까요?</p>
            <div className="max-h-32 overflow-y-auto text-[11px] font-mono text-zinc-500 space-y-1 break-all">
              {toggleConflict.conflicts.map((c) => (
                <div key={c}>{c}</div>
              ))}
            </div>
            <div className="flex justify-end gap-2 pt-1">
              <button type="button" onClick={() => setToggleConflict(null)} className="px-3 py-1.5 rounded-lg text-xs font-medium text-zinc-600 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800">
                취소
              </button>
              <button
                type="button"
                onClick={() => toggleSkill(toggleConflict.id, toggleConflict.on, true)}
                className="px-3 py-1.5 rounded-lg text-xs font-medium bg-[var(--blue)] text-white"
              >
                백업 후 덮어쓰기
              </button>
            </div>
          </div>
        </div>
      )}

      {showAdd && (
        <form onSubmit={handleAddBundle} className="mb-4 flex gap-2">
          <input
            type="text"
            value={addUrl}
            onChange={(e) => setAddUrl(e.target.value)}
            placeholder="Git 저장소 URL"
            className="flex-1 px-3 py-1.5 text-xs rounded-lg bg-[var(--surface-soft)] border border-[var(--border)] focus:outline-none"
          />
          <button type="submit" className="px-3 py-1.5 rounded-lg text-xs font-semibold bg-[var(--blue)] text-white">
            받기
          </button>
        </form>
      )}

      {isTemp ? (
        <div className="py-10 text-center text-sm text-[var(--secondary)] border-t border-[var(--border)]">
          임시 연결에서 스킬 사용 불가
        </div>
      ) : filePath && fileView ? (
        <div className="pt-4 border-t border-[var(--border)]">
          {fileView.html ? (
            <div ref={skillProseRef} className="ctm-prose" dangerouslySetInnerHTML={{ __html: fileView.html }} />
          ) : (
            <pre className="text-xs font-mono overflow-x-auto whitespace-pre-wrap">{fileView.content}</pre>
          )}
        </div>
      ) : (
        <div className="space-y-4">
          {data?.skill && (() => {
            const selfState = selfSkillStatus(devices, data.skill.id, data.skill.enabled);
            const hasOverrides = selfState.included.length > 0 || selfState.excluded.length > 0;
            const toggleLabel = hasOverrides
              ? data.skill.enabled
                ? "공통 켜짐"
                : "공통 꺼짐"
              : data.skill.enabled
                ? "켜짐"
                : "꺼짐";
            return (
              <div className="py-3 border-t border-[var(--border)] space-y-3">
                <div className="flex items-center justify-between gap-3">
                  <div className="min-w-0 pr-3">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="font-semibold text-sm">{data.skill.name}</span>
                      {selfState.included.length > 0 && (
                        <span className="text-[10px] px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-700 dark:text-emerald-300">
                          포함: {selfState.included.join(", ")}
                        </span>
                      )}
                      {selfState.excluded.length > 0 && (
                        <span className="text-[10px] px-1.5 py-0.5 rounded bg-amber-500/15 text-amber-700 dark:text-amber-300">
                          제외: {selfState.excluded.join(", ")}
                        </span>
                      )}
                    </div>
                    {(data.skill.problem || data.skill.description) && (
                      <div className="text-xs text-[var(--secondary)] mt-0.5">
                        {data.skill.problem ? `켤 수 없음: ${data.skill.problem}` : data.skill.description}
                      </div>
                    )}
                  </div>
                  {!isTemp && (
                    <button
                      type="button"
                      disabled={Boolean(data.skill.problem) && !data.skill.enabled}
                      onClick={() => toggleSkill(data.skill!.id, !data.skill!.enabled)}
                      className={`px-3 py-1.5 rounded-lg text-xs font-semibold shrink-0 disabled:opacity-50 ${
                        data.skill.enabled ? "bg-emerald-600 text-white" : "bg-[var(--hover)] text-[var(--secondary)]"
                      }`}
                    >
                      {toggleLabel}
                    </button>
                  )}
                </div>
                {devices.length > 0 && (
                  <div className="flex flex-wrap items-center gap-1.5 text-xs">
                    <span className="text-[var(--tertiary)]">기기별 상태:</span>
                    {devices.map((dev) => {
                      const active = activeDevicesForSkill([dev], data.skill!.id).length > 0;
                      const devOv = skillTargetSummary(dev.skills, data.skill!.id);
                      const devPartial = active && (devOv.included.length > 0 || devOv.excluded.length > 0);
                      return (
                        <a
                          key={dev.id}
                          href={deviceHref(dev.id)}
                          onClick={spaClick(() => onOpenDeviceSettings?.(dev.id))}
                          className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-md border transition-colors ${
                            active
                              ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300"
                              : "border-[var(--border)] text-[var(--tertiary)] hover:bg-[var(--hover)]"
                          }`}
                        >
                          <span>{dev.name}</span>
                          <span>{devPartial ? "일부 켜짐" : active ? "켜짐" : "꺼짐"}</span>
                        </a>
                      );
                    })}
                  </div>
                )}
              </div>
            );
          })()}
          <div className="border-t border-[var(--border)] divide-y divide-[var(--border)]">
            {(data?.entries || []).length === 0 ? (
              <div className="py-10 text-center text-sm text-[var(--secondary)]">항목 없음</div>
            ) : (
              data?.entries.map((entry) => {
                const isFile = entry.kind === "file";
                const href = isFile
                  ? skillHref(browsePath || skillParentPath(entry.path), activeSpace, entry.path)
                  : skillHref(entry.path, activeSpace);
                const label = entry.kind === "source" && entry.name === "own"
                  ? "내 스킬"
                  : entry.skill?.name || entry.name;
                const desc = entry.skill?.problem
                  ? `켤 수 없음: ${entry.skill.problem}`
                  : entry.skill?.description;
                return (
                  <a
                    key={entry.path}
                    href={href}
                    onClick={spaClick(() => {
                      if (isFile) onNavigate(browsePath || skillParentPath(entry.path), entry.path);
                      else onNavigate(entry.path);
                    })}
                    className="w-full flex items-center gap-3 py-3 px-2 text-left hover:bg-[var(--hover)] rounded-lg"
                  >
                    {isFile ? (
                      <FileText className="w-4 h-4 text-[var(--tertiary)] shrink-0" />
                    ) : entry.kind === "skill" ? (
                      <Layers className="w-4 h-4 text-[var(--blue)] shrink-0" />
                    ) : (
                      <Folder className="w-4 h-4 text-[var(--tertiary)] shrink-0" />
                    )}
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <span className="text-sm font-medium truncate">{label}</span>
                        {entry.update && (
                          <span className="text-[11px] px-1.5 py-0.5 rounded-full bg-amber-500/15 text-amber-700 dark:text-amber-300 font-semibold shrink-0">
                            {entry.update === "modified" ? "직접 수정됨" : "새 버전"}
                          </span>
                        )}
                      </div>
                      {desc && <div className="text-xs text-[var(--tertiary)] truncate">{desc}</div>}
                    </div>
                    {entry.kind === "skill" ? (() => {
                      const st = entry.skill
                        ? selfSkillStatus(devices, entry.skill.id, entry.skill.enabled)
                        : { label: "꺼짐", active: false, partial: false, included: [], excluded: [] };
                      return (
                        <div className="flex items-center gap-2 shrink-0">
                          {devices.length > 1 && entry.skill && (
                            <span className="text-[11px] text-[var(--tertiary)] tabular-nums">
                              기기 {activeDevicesForSkill(devices, entry.skill.id).length}/{devices.length}
                            </span>
                          )}
                          <span
                            className={`text-xs font-medium ${
                              st.active
                                ? "text-emerald-600 dark:text-emerald-400"
                                : "text-[var(--tertiary)]"
                            }`}
                          >
                            {st.label}
                          </span>
                        </div>
                      );
                    })() : entry.kind === "source" || entry.kind === "folder" ? (
                      entry.missing ? (
                        <span className="text-xs text-[var(--tertiary)] shrink-0">받지 않음</span>
                      ) : entry.skills > 0 ? (
                        <span
                          className={`text-xs tabular-nums shrink-0 ${
                            entry.enabled > 0
                              ? "text-emerald-600 dark:text-emerald-400 font-medium"
                              : "text-[var(--tertiary)]"
                          }`}
                        >
                          켜짐 {entry.enabled} / {entry.skills}
                        </span>
                      ) : entry.kind === "source" ? (
                        <span className="text-xs text-[var(--tertiary)] shrink-0">스킬 없음</span>
                      ) : null
                    ) : null}
                  </a>
                );
              })
            )}
          </div>
        </div>
      )}
    </div>
  );
};

interface MergedPluginHelp {
  name: string;
  guide?: GuideDoc;
  commands: HelpPage[];
  items: PluginHelpItem[];
}

export const HelpView: React.FC = () => {
  const [data, setData] = useState<HelpData | null>(null);
  const [helpError, setHelpError] = useState("");
  const [section, setSection] = useState<string>("setup");
  const contentRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    apiGet<HelpData>("help")
      .then((res) => {
        setData(res);
        setHelpError("");
      })
      .catch((err) => {
        setHelpError(err instanceof Error ? err.message : "도움말을 불러올 수 없습니다");
      });
  }, []);

  useEffect(() => {
    if (contentRef.current) {
      contentRef.current.scrollTop = 0;
    }
  }, [section]);

  const coreGuides: [string, string, string][] = data
    ? [
        ["setup", "ctm setup", data.setup],
        ["start", "ctm start 안내", data.start_guide],
      ]
    : [];

  const groupedPages = useMemo(() => {
    const groups: [string, HelpData["pages"]][] = [];
    const indexByGroup = new Map<string, number>();
    for (const page of data?.pages || []) {
      const key = page.group || "명령어";
      const idx = indexByGroup.get(key);
      if (idx === undefined) {
        indexByGroup.set(key, groups.length);
        groups.push([key, [page]]);
      } else {
        groups[idx][1].push(page);
      }
    }
    return groups;
  }, [data]);

  const pluginEntries = useMemo<MergedPluginHelp[]>(() => {
    const out: MergedPluginHelp[] = [];
    const seen = new Set<string>();
    for (const bp of data?.plugins || []) {
      const items = findPlugin(bp.name)?.help?.items || [];
      out.push({
        name: bp.name,
        guide: bp.guide,
        commands: bp.commands || [],
        items,
      });
      seen.add(bp.name);
    }
    for (const p of getPlugins()) {
      if (seen.has(p.name) || !p.help?.items?.length) continue;
      out.push({
        name: p.name,
        commands: [],
        items: p.help.items,
      });
    }
    return out;
  }, [data]);

  let activePlugin: MergedPluginHelp | undefined;
  let activePluginCmd: HelpPage | undefined;
  let activePluginItem: PluginHelpItem | undefined;
  if (section.startsWith("plugin-guide:")) {
    const name = section.slice("plugin-guide:".length);
    activePlugin = pluginEntries.find((p) => p.name === name);
  } else if (section.startsWith("plugin-cmd:")) {
    const rest = section.slice("plugin-cmd:".length);
    const sep = rest.indexOf(":");
    if (sep >= 0) {
      const name = rest.slice(0, sep);
      const cmdName = rest.slice(sep + 1);
      activePlugin = pluginEntries.find((p) => p.name === name);
      activePluginCmd = activePlugin?.commands.find((c) => c.command === cmdName);
    }
  } else if (section.startsWith("plugin-item:")) {
    const rest = section.slice("plugin-item:".length);
    const sep = rest.indexOf(":");
    if (sep >= 0) {
      const name = rest.slice(0, sep);
      const itemId = rest.slice(sep + 1);
      activePlugin = pluginEntries.find((p) => p.name === name);
      activePluginItem = activePlugin?.items.find((i) => i.id === itemId);
    }
  }

  const activeText =
    coreGuides.find(([k]) => k === section)?.[2] ||
    data?.pages.find((p) => p.command === section)?.content ||
    "";

  return (
    <div className="h-full flex flex-col md:flex-row overflow-hidden">
      <div className="md:hidden px-4 py-2.5 border-b border-[var(--border)] bg-[var(--surface-soft)]">
        <select
          aria-label="도움말 항목"
          value={section}
          onChange={(e) => setSection(e.target.value)}
          className="w-full text-sm font-medium bg-[var(--surface)] border border-[var(--border)] rounded-lg px-2.5 py-1.5"
        >
          <optgroup label="기본 안내">
            {coreGuides.map(([key, label]) => (
              <option key={key} value={key}>
                {label}
              </option>
            ))}
          </optgroup>
          {pluginEntries.length > 0 && (
            <optgroup label="플러그인">
              {pluginEntries.map((p) => (
                <React.Fragment key={p.name}>
                  {p.commands.map((cmd) => (
                    <option key={`plugin-cmd:${p.name}:${cmd.command}`} value={`plugin-cmd:${p.name}:${cmd.command}`}>
                      {cmd.parent ? `  ${cmd.command}` : cmd.command}
                    </option>
                  ))}
                  {p.guide && (
                    <option value={`plugin-guide:${p.name}`}>
                      {`${p.commands.length > 0 ? "  " : ""}${p.guide.title || p.name}`}
                    </option>
                  )}
                  {p.items.map((item) => (
                    <option key={`plugin-item:${p.name}:${item.id}`} value={`plugin-item:${p.name}:${item.id}`}>
                      {`${p.commands.length > 0 ? "  " : ""}${item.label}`}
                    </option>
                  ))}
                </React.Fragment>
              ))}
            </optgroup>
          )}
          {groupedPages.map(([group, pages]) => (
            <optgroup key={group} label={group}>
              {pages.map((p) => (
                <option key={p.command} value={p.command}>
                  {p.parent ? `  ${p.command}` : p.command}
                </option>
              ))}
            </optgroup>
          ))}
        </select>
      </div>

      <nav
        aria-label="도움말 목록"
        className="hidden md:block w-56 shrink-0 h-full overflow-y-auto thin-scroll border-r border-[var(--border)] bg-[var(--surface-soft)] p-3 space-y-0.5"
      >
        {coreGuides.map(([key, label]) => (
          <button
            key={key}
            type="button"
            aria-current={section === key ? "page" : undefined}
            onClick={() => setSection(key)}
            className={`w-full text-left px-2.5 py-1.5 rounded-lg text-[13px] font-medium ${
              section === key
                ? "bg-[var(--selected)] text-[var(--blue)]"
                : "text-[var(--secondary)] hover:bg-[var(--hover)] hover:text-[var(--text)]"
            }`}
          >
            {label}
          </button>
        ))}
        {pluginEntries.length > 0 && (
          <div className="pt-3 mt-3 border-t border-[var(--border)] space-y-0.5">
            <div className="px-2.5 pb-1 text-[11px] font-semibold text-[var(--tertiary)]">플러그인</div>
            {pluginEntries.map((p) => (
              <div key={p.name} className="space-y-0.5">
                {p.commands.map((cmd) => {
                  const key = `plugin-cmd:${p.name}:${cmd.command}`;
                  return (
                    <button
                      key={key}
                      type="button"
                      aria-current={section === key ? "page" : undefined}
                      onClick={() => setSection(key)}
                      className={`w-full text-left ${cmd.parent ? "pl-5 pr-2.5" : "px-2.5"} py-1.5 rounded-lg text-xs font-mono truncate ${
                        section === key
                          ? "bg-[var(--selected)] text-[var(--blue)] font-medium"
                          : "text-[var(--secondary)] hover:bg-[var(--hover)] hover:text-[var(--text)]"
                      }`}
                    >
                      {cmd.command}
                    </button>
                  );
                })}
                {p.guide && (
                  <button
                    type="button"
                    aria-current={section === `plugin-guide:${p.name}` ? "page" : undefined}
                    onClick={() => setSection(`plugin-guide:${p.name}`)}
                    className={`w-full text-left ${p.commands.length > 0 ? "pl-5 pr-2.5" : "px-2.5"} py-1.5 rounded-lg text-xs truncate ${
                      section === `plugin-guide:${p.name}`
                        ? "bg-[var(--selected)] text-[var(--blue)] font-medium"
                        : "text-[var(--secondary)] hover:bg-[var(--hover)] hover:text-[var(--text)]"
                    }`}
                  >
                    {p.guide.title || p.name}
                  </button>
                )}
                {p.items.map((item) => {
                  const key = `plugin-item:${p.name}:${item.id}`;
                  return (
                    <button
                      key={key}
                      type="button"
                      aria-current={section === key ? "page" : undefined}
                      onClick={() => setSection(key)}
                      className={`w-full text-left ${p.commands.length > 0 ? "pl-5 pr-2.5" : "px-2.5"} py-1.5 rounded-lg text-xs truncate ${
                        section === key
                          ? "bg-[var(--selected)] text-[var(--blue)] font-medium"
                          : "text-[var(--secondary)] hover:bg-[var(--hover)] hover:text-[var(--text)]"
                      }`}
                    >
                      {item.label}
                    </button>
                  );
                })}
              </div>
            ))}
          </div>
        )}
        {groupedPages.map(([group, pages]) => (
          <div key={group} className="pt-3 mt-3 border-t border-[var(--border)] space-y-0.5">
            <div className="px-2.5 pb-1 text-[11px] font-semibold text-[var(--tertiary)]">{group}</div>
            {pages.map((p) => (
              <button
                key={p.command}
                type="button"
                aria-current={section === p.command ? "page" : undefined}
                onClick={() => setSection(p.command)}
                className={`w-full text-left ${p.parent ? "pl-5 pr-2.5" : "px-2.5"} py-1.5 rounded-lg text-xs font-mono truncate ${
                  section === p.command
                    ? "bg-[var(--selected)] text-[var(--blue)] font-medium"
                    : "text-[var(--secondary)] hover:bg-[var(--hover)] hover:text-[var(--text)]"
                }`}
              >
                {p.command}
              </button>
            ))}
          </div>
        ))}
      </nav>

      <div ref={contentRef} className="flex-1 h-full overflow-y-auto thin-scroll px-6 py-6">
        <div className="max-w-3xl mx-auto">
          {section.startsWith("plugin-cmd:") && activePlugin && activePluginCmd ? (
            <pre className="text-[13px] font-mono leading-relaxed whitespace-pre-wrap break-words">
              {activePluginCmd.content}
            </pre>
          ) : section.startsWith("plugin-guide:") && activePlugin && activePlugin.guide ? (
            <pre className="text-[13px] font-mono leading-relaxed whitespace-pre-wrap break-words">
              {activePlugin.guide.content}
            </pre>
          ) : section.startsWith("plugin-item:") && activePlugin && activePluginItem ? (
            activePluginItem.render ? (
              activePluginItem.render()
            ) : (
              <pre className="text-[13px] font-mono leading-relaxed whitespace-pre-wrap break-words">
                {activePluginItem.content || ""}
              </pre>
            )
          ) : (
            <pre className="text-[13px] font-mono leading-relaxed whitespace-pre-wrap break-words">
              {activeText || helpError || "불러오는 중"}
            </pre>
          )}
        </div>
      </div>
    </div>
  );
};
