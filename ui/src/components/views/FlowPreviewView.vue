<script setup lang="ts">
import { ref } from "vue";
import { useAppStore } from "../../stores/useAppStore";
import AppIcon from "../ui/AppIcon.vue";

const app = useAppStore();
const narrowTab = ref<"steps" | "intr">("steps");
const selectedStep = ref(0);

const previewSteps = [
  { name: "识别活动入口", desc: "OCR「活动」 · ROI [1120, 64, 120, 48]", kind: "ocr" },
  { name: "点击开始挑战", desc: "Template「start_btn」 · 置信度 0.85", kind: "click" },
  { name: "等待结算画面", desc: "OCR「奖励」 · 超时 45s", kind: "wait" },
  { name: "领取并循环", desc: "点击空白处继续 · 最多 10 轮", kind: "loop" },
];

const previewInterrupts = [
  { name: "月卡弹窗拦截", desc: "命中「月相观测卡」→ 点击屏幕底部关闭" },
  { name: "网络波动重连", desc: "命中「重新连接」→ 点击确认并等待 5s" },
];
</script>

<template>
  <div class="page flow" :class="{ 'show-intr': narrowTab === 'intr' }">
    <!-- Left Column: Steps -->
    <aside class="f-col left">
      <div class="f-act">
        <h3>
          <AppIcon name="flow" size="sm" />
          <span>轻流程编排</span>
          <span class="beta">v2.0 预览</span>
        </h3>
        <div class="banner info" style="padding: 7px 9px">
          <AppIcon name="info" size="xs" />
          <span>当前为 v2.0 视觉预览态（只读），真实后台取帧、ROI 框选与执行将在 v2.0 Rust + MaaFramework 内核接入。</span>
        </div>
        <div class="seg f-tabs">
          <button type="button" :class="{ on: narrowTab === 'steps' }" @click="narrowTab = 'steps'">步骤</button>
          <button type="button" :class="{ on: narrowTab === 'intr' }" @click="narrowTab = 'intr'">弹窗中断</button>
        </div>
      </div>

      <div class="f-steps-wrap">
        <div class="f-colh">
          <span>示例步骤（只读）</span>
        </div>
        <div class="f-list">
          <div
            v-for="(s, idx) in previewSteps"
            :key="s.name"
            class="step"
            :class="{ on: selectedStep === idx }"
            @click="selectedStep = idx"
          >
            <span class="sn">{{ idx + 1 }}</span>
            <div class="s1"><span>{{ s.name }}</span></div>
            <div class="s2">{{ s.desc }}</div>
          </div>
        </div>
      </div>

      <div class="f-intr-wrap">
        <div class="f-colh"><span>全局弹窗中断（示例）</span></div>
        <div class="f-list">
          <div v-for="intr in previewInterrupts" :key="intr.name" class="intr">
            <div class="i1"><AppIcon name="shield" size="xs" /><span>{{ intr.name }}</span></div>
            <div class="i2">{{ intr.desc }}</div>
          </div>
        </div>
      </div>
    </aside>

    <!-- Middle Column: Preview Frame + Readonly Inspector -->
    <main class="f-mid">
      <div class="f-tool">
        <span class="badge st-stopped">只读预览</span>
        <span class="muted" style="font-size: 12px">未接入后端执行，不会对游戏发送任何输入</span>
        <div class="grow" />
        <button type="button" class="btn sm soft" @click="app.activePage = 'workbench'">
          返回任务队列
        </button>
      </div>

      <div class="frame-wrap">
        <div class="frame" style="display: grid; place-items: center; color: var(--text-tertiary)">
          <div style="text-align: center; padding: 16px 24px 48px">
            <AppIcon name="camera" size="lg" />
            <div style="margin-top: 8px; font-size: 13px; color: #dfe4e8">v2.0 实时 WGC 后台取帧与 ROI 框选画布</div>
            <div style="margin-top: 4px; font-size: 11px; color: #8a9097">将在 v2.0 Rust 内核上线后开放实时取帧与导出 Maa Pipeline JSON</div>
          </div>
          <div class="roi on" style="left: 68%; top: 70%; width: 25%; height: 22%">
            <span>#{{ selectedStep + 1 }} {{ previewSteps[selectedStep]?.name }}</span>
          </div>
        </div>
      </div>

      <div class="f-insp">
        <div class="grp-h">
          <AppIcon name="sliders" size="sm" />
          <b>步骤属性预览 · {{ previewSteps[selectedStep]?.name }}</b>
          <span class="overline">READONLY</span>
        </div>
        <div class="f-grid">
          <div class="fld">
            <label>步骤名称</label>
            <input class="input sm" :value="previewSteps[selectedStep]?.name" disabled />
          </div>
          <div class="fld">
            <label>识别方式</label>
            <input class="input sm mono" :value="previewSteps[selectedStep]?.kind" disabled />
          </div>
          <div class="fld full">
            <label>匹配规则摘要</label>
            <input class="input sm mono" :value="previewSteps[selectedStep]?.desc" disabled />
          </div>
        </div>
      </div>
    </main>

    <!-- Right Column: Interrupts -->
    <aside class="f-col right">
      <div class="f-colh">
        <AppIcon name="shield" size="xs" />
        <span>全局弹窗中断（示例）</span>
      </div>
      <div class="f-list">
        <div v-for="intr in previewInterrupts" :key="intr.name" class="intr">
          <div class="i1"><AppIcon name="shield" size="xs" /><span>{{ intr.name }}</span></div>
          <div class="i2">{{ intr.desc }}</div>
        </div>
      </div>
    </aside>
  </div>
</template>
