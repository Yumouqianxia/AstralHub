<script setup lang="ts">
import { computed } from "vue";

const props = defineProps<{
  markdown: string;
}>();

type InlineToken =
  | { kind: "text"; text: string }
  | { kind: "code"; text: string }
  | { kind: "strong"; text: string }
  | { kind: "em"; text: string }
  | { kind: "link"; text: string; href: string };

type BlockToken =
  | { kind: "hr" }
  | { kind: "heading"; level: number; tokens: InlineToken[] }
  | { kind: "quote"; lines: InlineToken[][] }
  | { kind: "ul"; items: InlineToken[][] }
  | { kind: "ol"; items: InlineToken[][] }
  | { kind: "p"; tokens: InlineToken[] };

function isSafeHttpUrl(raw: string): string {
  try {
    const parsed = new URL(raw);
    if (parsed.protocol === "https:" || parsed.protocol === "http:") {
      return parsed.href;
    }
  } catch {
    // invalid URL
  }
  return "";
}

function parseInline(raw: string): InlineToken[] {
  const out: InlineToken[] = [];
  const re = /`([^`\n]+)`|\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)|\*\*([^*]+?)\*\*|\*([^*\n]+?)\*/g;
  let lastIdx = 0;
  let m: RegExpExecArray | null;
  while ((m = re.exec(raw)) !== null) {
    if (m.index > lastIdx) {
      out.push({ kind: "text", text: raw.slice(lastIdx, m.index) });
    }
    if (m[1] !== undefined) {
      out.push({ kind: "code", text: m[1] });
    } else if (m[2] !== undefined && m[3] !== undefined) {
      const safe = isSafeHttpUrl(m[3]);
      if (safe) {
        out.push({ kind: "link", text: m[2], href: safe });
      } else {
        out.push({ kind: "text", text: m[2] });
      }
    } else if (m[4] !== undefined) {
      out.push({ kind: "strong", text: m[4] });
    } else if (m[5] !== undefined) {
      out.push({ kind: "em", text: m[5] });
    }
    lastIdx = re.lastIndex;
  }
  if (lastIdx < raw.length) {
    out.push({ kind: "text", text: raw.slice(lastIdx) });
  }
  return out;
}

const blocks = computed<BlockToken[]>(() => {
  const lines = String(props.markdown || "").replace(/\r\n?/g, "\n").split("\n");
  const out: BlockToken[] = [];
  let curUl: InlineToken[][] | null = null;
  let curOl: InlineToken[][] | null = null;
  let curQuote: InlineToken[][] | null = null;

  const flush = () => {
    if (curUl) {
      out.push({ kind: "ul", items: curUl });
      curUl = null;
    }
    if (curOl) {
      out.push({ kind: "ol", items: curOl });
      curOl = null;
    }
    if (curQuote) {
      out.push({ kind: "quote", lines: curQuote });
      curQuote = null;
    }
  };

  for (const rawLine of lines) {
    const trimmed = rawLine.trim();
    if (!trimmed) {
      flush();
      continue;
    }
    if (/^(-{3,}|\*{3,}|_{3,})$/.test(trimmed)) {
      flush();
      out.push({ kind: "hr" });
      continue;
    }
    const h = trimmed.match(/^(#{1,4})\s+(.+)$/);
    if (h) {
      flush();
      out.push({ kind: "heading", level: h[1]!.length, tokens: parseInline(h[2]!) });
      continue;
    }
    const q = trimmed.match(/^>\s?(.*)$/);
    if (q) {
      if (curUl || curOl) flush();
      if (!curQuote) curQuote = [];
      curQuote.push(parseInline(q[1]!));
      continue;
    }
    const ul = trimmed.match(/^[-*+]\s+(.+)$/);
    if (ul) {
      if (curOl || curQuote) flush();
      if (!curUl) curUl = [];
      curUl.push(parseInline(ul[1]!));
      continue;
    }
    const ol = trimmed.match(/^\d+\.\s+(.+)$/);
    if (ol) {
      if (curUl || curQuote) flush();
      if (!curOl) curOl = [];
      curOl.push(parseInline(ol[1]!));
      continue;
    }
    flush();
    out.push({ kind: "p", tokens: parseInline(trimmed) });
  }
  flush();
  return out;
});
</script>

<template>
  <div class="notes">
    <template v-for="(blk, idx) in blocks" :key="idx">
      <hr v-if="blk.kind === 'hr'" />
      <h4 v-else-if="blk.kind === 'heading' && blk.level <= 2">
        <template v-for="(tok, ti) in blk.tokens" :key="ti">
          <code v-if="tok.kind === 'code'">{{ tok.text }}</code>
          <strong v-else-if="tok.kind === 'strong'">{{ tok.text }}</strong>
          <em v-else-if="tok.kind === 'em'">{{ tok.text }}</em>
          <a v-else-if="tok.kind === 'link'" :href="tok.href" target="_blank" rel="noopener noreferrer">{{ tok.text }}</a>
          <template v-else>{{ tok.text }}</template>
        </template>
      </h4>
      <h5 v-else-if="blk.kind === 'heading'">
        <template v-for="(tok, ti) in blk.tokens" :key="ti">
          <code v-if="tok.kind === 'code'">{{ tok.text }}</code>
          <strong v-else-if="tok.kind === 'strong'">{{ tok.text }}</strong>
          <em v-else-if="tok.kind === 'em'">{{ tok.text }}</em>
          <a v-else-if="tok.kind === 'link'" :href="tok.href" target="_blank" rel="noopener noreferrer">{{ tok.text }}</a>
          <template v-else>{{ tok.text }}</template>
        </template>
      </h5>
      <blockquote v-else-if="blk.kind === 'quote'">
        <p v-for="(line, li) in blk.lines" :key="li">
          <template v-for="(tok, ti) in line" :key="ti">
            <code v-if="tok.kind === 'code'">{{ tok.text }}</code>
            <strong v-else-if="tok.kind === 'strong'">{{ tok.text }}</strong>
            <em v-else-if="tok.kind === 'em'">{{ tok.text }}</em>
            <a v-else-if="tok.kind === 'link'" :href="tok.href" target="_blank" rel="noopener noreferrer">{{ tok.text }}</a>
            <template v-else>{{ tok.text }}</template>
          </template>
        </p>
      </blockquote>
      <ul v-else-if="blk.kind === 'ul'">
        <li v-for="(item, li) in blk.items" :key="li">
          <template v-for="(tok, ti) in item" :key="ti">
            <code v-if="tok.kind === 'code'">{{ tok.text }}</code>
            <strong v-else-if="tok.kind === 'strong'">{{ tok.text }}</strong>
            <em v-else-if="tok.kind === 'em'">{{ tok.text }}</em>
            <a v-else-if="tok.kind === 'link'" :href="tok.href" target="_blank" rel="noopener noreferrer">{{ tok.text }}</a>
            <template v-else>{{ tok.text }}</template>
          </template>
        </li>
      </ul>
      <ol v-else-if="blk.kind === 'ol'">
        <li v-for="(item, li) in blk.items" :key="li">
          <template v-for="(tok, ti) in item" :key="ti">
            <code v-if="tok.kind === 'code'">{{ tok.text }}</code>
            <strong v-else-if="tok.kind === 'strong'">{{ tok.text }}</strong>
            <em v-else-if="tok.kind === 'em'">{{ tok.text }}</em>
            <a v-else-if="tok.kind === 'link'" :href="tok.href" target="_blank" rel="noopener noreferrer">{{ tok.text }}</a>
            <template v-else>{{ tok.text }}</template>
          </template>
        </li>
      </ol>
      <p v-else>
        <template v-for="(tok, ti) in blk.tokens" :key="ti">
          <code v-if="tok.kind === 'code'">{{ tok.text }}</code>
          <strong v-else-if="tok.kind === 'strong'">{{ tok.text }}</strong>
          <em v-else-if="tok.kind === 'em'">{{ tok.text }}</em>
          <a v-else-if="tok.kind === 'link'" :href="tok.href" target="_blank" rel="noopener noreferrer">{{ tok.text }}</a>
          <template v-else>{{ tok.text }}</template>
        </template>
      </p>
    </template>
  </div>
</template>
