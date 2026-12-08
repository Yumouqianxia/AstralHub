import { HttpTransport } from "./httpTransport";
import type { AstralTransport } from "./transport";

export const transport: AstralTransport = new HttpTransport();
export { TransportError } from "./transport";
export type { AstralTransport } from "./transport";
export * from "./types";
