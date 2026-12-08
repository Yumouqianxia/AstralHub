export interface TauriWindowLike {
  minimize: () => Promise<void>;
  toggleMaximize: () => Promise<void>;
  close: () => Promise<void>;
  startDragging: () => Promise<void>;
  isMaximized: () => Promise<boolean>;
}

interface TauriGlobal {
  window?: {
    getCurrentWindow?: () => TauriWindowLike;
  };
}

export function getTauriWindow(): TauriWindowLike | null {
  if (typeof window === "undefined") return null;
  const g = (window as unknown as { __TAURI__?: TauriGlobal }).__TAURI__;
  const getter = g?.window?.getCurrentWindow;
  if (typeof getter !== "function") return null;
  try {
    return getter();
  } catch {
    return null;
  }
}

export function isTauriDesktop(): boolean {
  return getTauriWindow() !== null;
}
