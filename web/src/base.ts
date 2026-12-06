function readBasePath(): string {
  const el = document.querySelector('meta[name="ctm-base"]');
  const raw = (el?.getAttribute("content") ?? "").trim();
  if (!raw || raw === "/") return "";
  return ("/" + raw.replace(/^\/+/, "")).replace(/\/+$/, "");
}

const basePath = readBasePath();

export function appPath(path = ""): string {
  if (!path || path === "/") return basePath + "/";
  if (path.startsWith("?")) return basePath + "/" + path;
  return basePath + "/" + path.replace(/^\/+/, "");
}
