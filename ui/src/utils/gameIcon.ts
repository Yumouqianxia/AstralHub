import wuwaIconUrl from "../assets/wuwa-icon.png";

export function resolveGameIcon(
  game: { id?: string; name?: string; iconImage?: string } | null | undefined,
): string {
  if (!game) return "";
  if (game.iconImage) return game.iconImage;
  const key = `${game.id || ""} ${game.name || ""}`.toLowerCase();
  if (key.includes("wuwa") || key.includes("鸣潮") || key.includes("wuthering")) {
    return wuwaIconUrl;
  }
  return "";
}
