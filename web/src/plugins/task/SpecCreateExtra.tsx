import React, { useEffect, useState } from "react";
import { apiGet } from "../../api";
import type { PluginCreateExtraProps } from "../types";

interface BoardSpec {
  id: string;
  title: string;
}

export const SpecCreateExtra: React.FC<PluginCreateExtraProps> = ({ space, extra, setExtra }) => {
  const [specs, setSpecs] = useState<BoardSpec[]>([]);

  useEffect(() => {
    if (!space || space === "shared") return;
    let cancelled = false;
    apiGet<{ specs: BoardSpec[] }>("plugins/spec/board", { space })
      .then((res) => {
        if (cancelled) return;
        const list = res.specs || [];
        setSpecs(list);
        setExtra((prev) => (prev.spec || list.length === 0 ? prev : { ...prev, spec: list[0].id }));
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [space]);

  return (
    <div>
      <label className="block font-medium text-zinc-600 dark:text-zinc-300 mb-1">소속 스펙</label>
      <select
        required
        value={extra.spec || ""}
        onChange={(e) => setExtra({ ...extra, spec: e.target.value })}
        className="w-full px-3 py-2 rounded-lg bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-700"
      >
        {specs.length === 0 && (
          <option value="" disabled>
            스펙을 먼저 만드세요
          </option>
        )}
        {specs.map((sp) => (
          <option key={sp.id} value={sp.id}>
            {sp.title || sp.id}
          </option>
        ))}
      </select>
    </div>
  );
};
