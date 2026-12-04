import React, { useEffect, useState } from "react";
import {
  AlertCircle,
  ArrowLeft,
  BookOpen,
  Check,
  FileText,
  Folder,
  History,
  Layers,
  Plus,
  RotateCcw,
  ShieldCheck,
} from "lucide-react";
import { apiGet, apiPost } from "../api";
import type { AttentionData, HelpData, OverviewSpace, SkillBrowseData } from "../types";

export const OverviewView: React.FC<{
  spaces: OverviewSpace[];
  onSelectSpace: (id: string) => void;
  onSelectDoc: (path: string) => void;
}> = ({ spaces, onSelectSpace, onSelectDoc }) => {
  return (
    <div className="max-w-4xl mx-auto px-6 py-8">
      <div className="flex flex-wrap items-center justify-between gap-3 mb-6">
        <div>
          <h1 className="text-xl font-bold tracking-tight">워크스페이스</h1>
          <p className="text-xs text-zinc-500 dark:text-zinc-400 mt-0.5">
            워크스페이스를 선택하면 좌측 트리에서 지식과 스펙·작업을 바로 탐색할 수 있습니다
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => onSelectDoc("knowledge/index.md")}
            className="px-3 py-1.5 rounded-lg text-xs font-medium border border-zinc-200 dark:border-zinc-800 hover:bg-zinc-100 dark:hover:bg-zinc-800"
          >
            루트 목차
          </button>
          <button
            type="button"
            onClick={() => onSelectDoc("knowledge/log.md")}
            className="px-3 py-1.5 rounded-lg text-xs font-medium border border-zinc-200 dark:border-zinc-800 hover:bg-zinc-100 dark:hover:bg-zinc-800"
          >
            변경 로그
          </button>
        </div>
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
        {spaces.map((sp) => (
          <button
            key={sp.id}
            type="button"
            onClick={() => onSelectSpace(sp.id)}
            className="text-left p-4 rounded-xl border border-zinc-200 dark:border-zinc-800 bg-white dark:bg-zinc-900/40 hover:border-indigo-300 dark:hover:border-indigo-500/50 hover:shadow-xs transition-all"
          >
            <div className="flex items-center justify-between gap-2 mb-2">
              <span className="font-semibold text-sm truncate">
                {sp.id === "shared" ? "shared (공용)" : sp.id}
              </span>
              {sp.attention > 0 && (
                <span className="text-[11px] px-1.5 py-0.5 rounded-full bg-amber-100 text-amber-800 dark:bg-amber-500/20 dark:text-amber-300 font-medium tabular-nums">
                  확인 {sp.attention}
                </span>
              )}
            </div>
            <div className="flex items-center gap-3 text-xs text-zinc-500 dark:text-zinc-400 tabular-nums">
              <span>지식 {sp.docs}</span>
              {sp.id !== "shared" && (
                <>
                  <span>스펙 {sp.specs}</span>
                  <span>작업 {sp.tasks}</span>
                </>
              )}
            </div>
          </button>
        ))}
      </div>
    </div>
  );
};

export const AttentionView: React.FC<{
  onSelectDoc: (path: string) => void;
  onRefresh: () => void;
  onToast: (msg: string) => void;
}> = ({ onSelectDoc, onRefresh, onToast }) => {
  const [data, setData] = useState<AttentionData | null>(null);
  const [loading, setLoading] = useState(true);
  const [selectedCommit, setSelectedCommit] = useState<string>("");
  const [commitDiff, setCommitDiff] = useState<string>("");

  const load = async () => {
    setLoading(true);
    try {
      const res = await apiGet<AttentionData>("attention");
      setData(res);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void load();
  }, []);

  const verifyOne = async (path: string) => {
    await apiPost("doc-verify", { path, by: "human" });
    onToast("확인 표시했습니다");
    await load();
    onRefresh();
  };

  const openDiff = async (id: string) => {
    if (selectedCommit === id) {
      setSelectedCommit("");
      setCommitDiff("");
      return;
    }
    setSelectedCommit(id);
    const res = await apiGet<{ diff: string }>("history-diff", { id });
    setCommitDiff(res.diff || "");
  };

  const revert = async (id: string) => {
    if (!window.confirm("이 커밋을 되돌릴까요?")) return;
    await apiPost("history-revert", { id });
    onToast("되돌렸습니다");
    setSelectedCommit("");
    await load();
    onRefresh();
  };

  if (loading && !data) {
    return <div className="p-8 text-sm text-zinc-400">불러오는 중...</div>;
  }

  return (
    <div className="max-w-4xl mx-auto px-6 py-8 space-y-8">
      <div>
        <h1 className="text-xl font-bold tracking-tight">확인 필요</h1>
        <p className="text-xs text-zinc-500 dark:text-zinc-400 mt-0.5">
          사람 확인이 필요한 문서, 구조 검사 결과, 최근 변경 이력
        </p>
      </div>

      <section>
        <h2 className="text-sm font-semibold mb-2.5 flex items-center gap-2">
          <ShieldCheck className="w-4 h-4 text-amber-500" />
          <span>확인 대기 문서 ({data?.items.length || 0})</span>
        </h2>
        {!data || data.items.length === 0 ? (
          <div className="rounded-xl border border-dashed border-zinc-200 dark:border-zinc-800 p-6 text-center text-xs text-zinc-400">
            확인할 문서가 없습니다
          </div>
        ) : (
          <div className="border border-zinc-200 dark:border-zinc-800 rounded-xl divide-y divide-zinc-200 dark:divide-zinc-800 bg-white dark:bg-zinc-900/40">
            {data.items.map((item) => (
              <div key={item.path} className="flex items-center justify-between gap-3 px-4 py-2.5">
                <button type="button" onClick={() => onSelectDoc(item.path)} className="text-left min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className="text-sm font-medium truncate hover:text-indigo-600 dark:hover:text-indigo-400">
                      {item.title}
                    </span>
                    <span className="text-[11px] px-1.5 py-0.5 rounded bg-zinc-100 dark:bg-zinc-800 text-zinc-500">
                      {item.space}
                    </span>
                    {item.demoted && (
                      <span className="text-[11px] px-1.5 py-0.5 rounded bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300">
                        재확인
                      </span>
                    )}
                  </div>
                  <div className="text-xs font-mono text-zinc-400 truncate mt-0.5">{item.path}</div>
                </button>
                <button
                  type="button"
                  onClick={() => verifyOne(item.path)}
                  className="inline-flex items-center gap-1 px-2.5 py-1 rounded-md text-xs font-medium bg-emerald-50 text-emerald-700 hover:bg-emerald-100 dark:bg-emerald-500/15 dark:text-emerald-300 shrink-0"
                >
                  <Check className="w-3.5 h-3.5" />
                  <span>확인</span>
                </button>
              </div>
            ))}
          </div>
        )}
      </section>

      {data && data.issues.length > 0 && (
        <section>
          <h2 className="text-sm font-semibold mb-2.5 flex items-center gap-2">
            <AlertCircle className="w-4 h-4 text-red-500" />
            <span>문서 검사 ({data.issues.length})</span>
          </h2>
          <div className="border border-zinc-200 dark:border-zinc-800 rounded-xl divide-y divide-zinc-200 dark:divide-zinc-800 bg-white dark:bg-zinc-900/40">
            {data.issues.map((iss, idx) => (
              <button
                key={`${iss.path}-${iss.code}-${idx}`}
                type="button"
                onClick={() => onSelectDoc(iss.path)}
                className="w-full text-left px-4 py-2.5 hover:bg-zinc-50 dark:hover:bg-zinc-800/40 flex items-start gap-2.5"
              >
                <span
                  className={`text-[10.5px] px-1.5 py-0.5 rounded font-medium mt-0.5 shrink-0 ${
                    iss.severity === "error"
                      ? "bg-red-50 text-red-700 dark:bg-red-500/15 dark:text-red-300"
                      : "bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300"
                  }`}
                >
                  {iss.severity}
                </span>
                <div className="min-w-0 flex-1">
                  <div className="text-xs font-medium">{iss.message}</div>
                  <div className="text-[11px] font-mono text-zinc-400 truncate mt-0.5">{iss.path}</div>
                </div>
              </button>
            ))}
          </div>
        </section>
      )}

      {data && data.history.length > 0 && (
        <section>
          <h2 className="text-sm font-semibold mb-2.5 flex items-center gap-2">
            <History className="w-4 h-4 text-zinc-500" />
            <span>최근 변경</span>
          </h2>
          <div className="border border-zinc-200 dark:border-zinc-800 rounded-xl divide-y divide-zinc-200 dark:divide-zinc-800 bg-white dark:bg-zinc-900/40">
            {data.history.map((entry) => (
              <div key={entry.id} className="px-4 py-2.5">
                <div className="flex items-center justify-between gap-3">
                  <button
                    type="button"
                    onClick={() => openDiff(entry.id)}
                    className="text-left min-w-0 flex-1"
                  >
                    <div className="text-xs font-medium truncate hover:text-indigo-600 dark:hover:text-indigo-400">
                      {entry.subject}
                    </div>
                    <div className="text-[11px] text-zinc-400 mt-0.5">
                      {new Date(entry.at * 1000).toLocaleString("ko-KR")} ·{" "}
                      <span className="font-mono">{entry.id.slice(0, 7)}</span>
                    </div>
                  </button>
                  <button
                    type="button"
                    onClick={() => revert(entry.id)}
                    className="inline-flex items-center gap-1 px-2 py-1 rounded text-xs text-zinc-500 hover:bg-zinc-100 dark:hover:bg-zinc-800"
                  >
                    <RotateCcw className="w-3 h-3" />
                    <span>되돌리기</span>
                  </button>
                </div>
                {selectedCommit === entry.id && (
                  <pre className="mt-2.5 p-3 rounded-lg bg-zinc-50 dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 text-[11.5px] font-mono overflow-x-auto max-h-80">
                    {commitDiff || "변경 없음"}
                  </pre>
                )}
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  );
};

export const SkillsView: React.FC<{ onToast: (msg: string) => void }> = ({ onToast }) => {
  const [browsePath, setBrowsePath] = useState("");
  const [data, setData] = useState<SkillBrowseData | null>(null);
  const [fileView, setFileView] = useState<{ path: string; name: string; html?: string; content: string } | null>(null);
  const [addUrl, setAddUrl] = useState("");
  const [showAdd, setShowAdd] = useState(false);
  const [error, setError] = useState("");

  const load = async (p: string) => {
    setError("");
    setFileView(null);
    try {
      const res = await apiGet<SkillBrowseData>("skill-browse", { path: p });
      setData(res);
    } catch (err) {
      setError(err instanceof Error ? err.message : "스킬을 불러올 수 없습니다");
    }
  };

  useEffect(() => {
    void load(browsePath);
  }, [browsePath]);

  const openFile = async (p: string) => {
    try {
      const res = await apiGet<{ path: string; name: string; html?: string; content: string }>("skill-file", { path: p });
      setFileView(res);
    } catch (err) {
      setError(err instanceof Error ? err.message : "파일을 열 수 없습니다");
    }
  };

  const toggleSkill = async (id: string, on: boolean) => {
    try {
      await apiPost("skill-set", { ids: [id], on });
      onToast(on ? "스킬을 켰습니다" : "스킬을 껐습니다");
      await load(browsePath);
    } catch (err) {
      setError(err instanceof Error ? err.message : "변경에 실패했습니다");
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
      setError(err instanceof Error ? err.message : "스킬 추가 실패");
    }
  };

  return (
    <div className="max-w-4xl mx-auto px-6 py-8">
      <div className="flex items-center justify-between gap-3 mb-5">
        <div className="flex items-center gap-2">
          {(browsePath || fileView) && (
            <button
              type="button"
              onClick={() => {
                if (fileView) setFileView(null);
                else setBrowsePath(data?.parent || "");
              }}
              className="p-1.5 rounded-lg hover:bg-zinc-100 dark:hover:bg-zinc-800"
            >
              <ArrowLeft className="w-4 h-4" />
            </button>
          )}
          <div>
            <h1 className="text-xl font-bold tracking-tight">스킬</h1>
            <p className="text-xs font-mono text-zinc-400">{fileView ? fileView.path : browsePath || "skills/"}</p>
          </div>
        </div>
        <button
          type="button"
          onClick={() => setShowAdd((v) => !v)}
          className="inline-flex items-center gap-1 px-3 py-1.5 rounded-lg text-xs font-medium bg-indigo-600 hover:bg-indigo-700 text-white"
        >
          <Plus className="w-3.5 h-3.5" />
          <span>묶음 받기</span>
        </button>
      </div>

      {showAdd && (
        <form onSubmit={handleAddBundle} className="mb-4 flex gap-2">
          <input
            type="text"
            value={addUrl}
            onChange={(e) => setAddUrl(e.target.value)}
            placeholder="Git 저장소 URL 입력..."
            className="flex-1 px-3 py-1.5 text-xs rounded-lg bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-700"
          />
          <button type="submit" className="px-3 py-1.5 rounded-lg text-xs font-medium bg-indigo-600 text-white">
            받기
          </button>
        </form>
      )}

      {error && <div className="mb-4 p-3 rounded-lg bg-red-50 dark:bg-red-950/30 text-xs text-red-600">{error}</div>}

      {fileView ? (
        <div className="border border-zinc-200 dark:border-zinc-800 rounded-xl p-6 bg-white dark:bg-zinc-900/40">
          {fileView.html ? (
            <div className="ctm-prose" dangerouslySetInnerHTML={{ __html: fileView.html }} />
          ) : (
            <pre className="text-xs font-mono overflow-x-auto whitespace-pre-wrap">{fileView.content}</pre>
          )}
        </div>
      ) : (
        <div className="space-y-4">
          {data?.skill && (
            <div className="flex items-center justify-between p-4 rounded-xl border border-zinc-200 dark:border-zinc-800 bg-white dark:bg-zinc-900/40">
              <div>
                <div className="font-semibold text-sm">{data.skill.name}</div>
                {data.skill.description && <div className="text-xs text-zinc-500 mt-0.5">{data.skill.description}</div>}
              </div>
              <button
                type="button"
                onClick={() => toggleSkill(data.skill!.id, !data.skill!.enabled)}
                className={`px-3 py-1.5 rounded-lg text-xs font-medium ${
                  data.skill.enabled
                    ? "bg-emerald-600 text-white"
                    : "bg-zinc-200 dark:bg-zinc-800 text-zinc-700 dark:text-zinc-300"
                }`}
              >
                {data.skill.enabled ? "켜짐" : "꺼짐"}
              </button>
            </div>
          )}
          <div className="border border-zinc-200 dark:border-zinc-800 rounded-xl divide-y divide-zinc-200 dark:divide-zinc-800 bg-white dark:bg-zinc-900/40">
            {(data?.entries || []).length === 0 ? (
              <div className="p-8 text-center text-xs text-zinc-400">항목이 없습니다</div>
            ) : (
              data?.entries.map((entry) => (
                <button
                  key={entry.path}
                  type="button"
                  onClick={() => {
                    if (entry.kind === "file") void openFile(entry.path);
                    else setBrowsePath(entry.path);
                  }}
                  className="w-full flex items-center gap-2.5 px-4 py-2.5 text-left hover:bg-zinc-50 dark:hover:bg-zinc-800/40"
                >
                  {entry.kind === "file" ? (
                    <FileText className="w-4 h-4 text-zinc-400 shrink-0" />
                  ) : entry.kind === "skill" ? (
                    <Layers className="w-4 h-4 text-indigo-500 shrink-0" />
                  ) : (
                    <Folder className="w-4 h-4 text-zinc-400 shrink-0" />
                  )}
                  <div className="min-w-0 flex-1">
                    <div className="text-sm font-medium truncate">{entry.title || entry.name}</div>
                    {entry.description && <div className="text-xs text-zinc-400 truncate">{entry.description}</div>}
                  </div>
                  {entry.kind === "skill" && (
                    <span
                      className={`text-[11px] px-2 py-0.5 rounded-full ${
                        entry.enabled
                          ? "bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300"
                          : "bg-zinc-100 text-zinc-500 dark:bg-zinc-800"
                      }`}
                    >
                      {entry.enabled ? "켜짐" : "꺼짐"}
                    </span>
                  )}
                </button>
              ))
            )}
          </div>
        </div>
      )}
    </div>
  );
};

export const HelpView: React.FC = () => {
  const [data, setData] = useState<HelpData | null>(null);
  const [section, setSection] = useState<string>("setup");

  useEffect(() => {
    apiGet<HelpData>("help").then(setData).catch(() => {});
  }, []);

  const guides: [string, string, string][] = data
    ? [
        ["setup", "ctm setup", data.setup],
        ["start", "ctm start 안내", data.start_guide],
        ["spec-guide", "스펙 작성 가이드", data.spec_guide],
        ["task-guide", "작업 작성 가이드", data.task_guide],
      ]
    : [];

  const activeText =
    guides.find(([k]) => k === section)?.[2] ||
    data?.pages.find((p) => p.command === section)?.content ||
    "";

  return (
    <div className="max-w-5xl mx-auto px-6 py-8">
      <div className="flex items-center gap-2 mb-5">
        <BookOpen className="w-5 h-5 text-indigo-500" />
        <h1 className="text-xl font-bold tracking-tight">도움말</h1>
      </div>
      <div className="grid grid-cols-1 md:grid-cols-[220px_1fr] gap-5">
        <nav className="space-y-1">
          {guides.map(([key, label]) => (
            <button
              key={key}
              type="button"
              onClick={() => setSection(key)}
              className={`w-full text-left px-3 py-1.5 rounded-lg text-xs font-medium ${
                section === key
                  ? "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300"
                  : "text-zinc-600 dark:text-zinc-400 hover:bg-zinc-100 dark:hover:bg-zinc-800"
              }`}
            >
              {label}
            </button>
          ))}
          {data && data.pages.length > 0 && (
            <div className="pt-3 mt-3 border-t border-zinc-200 dark:border-zinc-800 space-y-0.5">
              <div className="px-3 pb-1 text-[11px] font-semibold text-zinc-400 uppercase">CLI 명령</div>
              {data.pages.map((p) => (
                <button
                  key={p.command}
                  type="button"
                  onClick={() => setSection(p.command)}
                  className={`w-full text-left px-3 py-1 rounded-md text-xs font-mono truncate ${
                    section === p.command
                      ? "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300"
                      : "text-zinc-500 hover:bg-zinc-100 dark:hover:bg-zinc-800"
                  }`}
                >
                  {p.command}
                </button>
              ))}
            </div>
          )}
        </nav>
        <pre className="p-5 rounded-xl bg-zinc-50 dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 text-xs font-mono leading-relaxed whitespace-pre-wrap overflow-x-auto">
          {activeText || "불러오는 중..."}
        </pre>
      </div>
    </div>
  );
};
