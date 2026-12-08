<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useAppStore } from "../stores/useAppStore";
import { useConsoleStore } from "../stores/useConsoleStore";
import AppIcon from "../components/ui/AppIcon.vue";
import { resolveGameIcon } from "../utils/gameIcon";

const app = useAppStore();
const consoleStore = useConsoleStore();

const editingGame = computed(() =>
  app.editingGameId ? consoleStore.games.find((g) => g.id === app.editingGameId) || null : null,
);

const name = ref("");
const iconText = ref("");
const subtitle = ref("");
const iconImage = ref("");
const fileInputRef = ref<HTMLInputElement | null>(null);
const previewIcon = computed(() =>
  resolveGameIcon({ id: editingGame.value?.id, name: name.value, iconImage: iconImage.value }),
);

onMounted(() => {
  const g = editingGame.value;
  name.value = g?.name || "";
  iconText.value = g?.iconText || "";
  subtitle.value = g?.subtitle || "";
  iconImage.value = g?.iconImage || "";
});

function onIconFileSelected(e: Event) {
  const inp = e.target as HTMLInputElement;
  const file = inp.files?.[0];
  inp.value = "";
  if (!file) return;
  const reader = new FileReader();
  reader.onload = () => {
    const img = new Image();
    img.onload = () => {
      const size = 96;
      const canvas = document.createElement("canvas");
      canvas.width = size;
      canvas.height = size;
      const ctx = canvas.getContext("2d");
      if (!ctx) return;
      const minSide = Math.min(img.width, img.height);
      const sx = (img.width - minSide) / 2;
      const sy = (img.height - minSide) / 2;
      ctx.drawImage(img, sx, sy, minSide, minSide, 0, 0, size, size);
      iconImage.value = canvas.toDataURL("image/png");
    };
    img.onerror = () => app.showToast("无法解析该图标图片，请换一张 PNG/JPG/ICO", "error");
    img.src = String(reader.result || "");
  };
  reader.readAsDataURL(file);
}

function onSave() {
  if (!name.value.trim()) {
    app.showToast("请输入游戏名称", "warn");
    return;
  }
  consoleStore.upsertGameSpace({
    id: app.editingGameId,
    name: name.value,
    iconText: iconText.value,
    iconImage: iconImage.value,
    subtitle: subtitle.value,
  });
  app.closeModal();
}

function onDelete() {
  const g = editingGame.value;
  if (!g) return;
  if (!window.confirm(`确定删除游戏空间「${g.name}」吗？（不会删除 Yotta 本地工作流文件，仅移出星枢侧边栏）`)) {
    return;
  }
  consoleStore.deleteGameSpace(g.id);
  app.closeModal();
}
</script>

<template>
  <div class="scrim" @click="app.closeModal()" />
  <div class="dlg" style="--w: 480px" role="dialog" aria-label="游戏空间管理">
    <div class="dlg-h">
      <AppIcon name="layers" />
      <div>
        <h3>{{ editingGame ? `编辑游戏空间 · ${editingGame.name}` : "添加自定义游戏空间" }}</h3>
        <p>自定义侧边栏图标、名称与副标题</p>
      </div>
      <button type="button" class="ibtn" title="关闭" @click="app.closeModal()">
        <AppIcon name="x" size="sm" />
      </button>
    </div>

    <div class="dlg-b">
      <div class="row" style="gap: 14px">
        <div class="icon-prev">
          <img v-if="previewIcon" :src="previewIcon" alt="preview" />
          <span v-else>{{ iconText.trim() || name.trim().slice(0, 1) || "游" }}</span>
        </div>
        <div style="display: flex; flex-direction: column; gap: 6px; flex: 1">
          <div class="row">
            <input
              ref="fileInputRef"
              type="file"
              accept="image/*"
              style="display: none"
              @change="onIconFileSelected"
            />
            <button type="button" class="btn sm secondary" @click="fileInputRef?.click()">
              <AppIcon name="image" size="xs" />
              <span>上传图标图片</span>
            </button>
            <button v-if="iconImage" type="button" class="btn sm ghost" @click="iconImage = ''">
              清除图片
            </button>
          </div>
          <span class="muted" style="font-size: 11px">自动居中裁剪为 96×96 PNG 嵌入本地配置</span>
        </div>
      </div>

      <div class="fld">
        <label>游戏名称</label>
        <input v-model="name" class="input" placeholder="如 鸣潮 / 绝区零" />
      </div>

      <div class="fld">
        <label>图标文字（1~2 字，无图片时显示）</label>
        <input v-model="iconText" class="input" maxlength="2" placeholder="如 鸣" />
      </div>

      <div class="fld">
        <label>副标题（可选）</label>
        <input v-model="subtitle" class="input" placeholder="如 Wuthering Waves · 纯后台套件" />
      </div>
    </div>

    <div class="dlg-f">
      <button v-if="editingGame" type="button" class="btn danger" @click="onDelete">删除空间</button>
      <div class="r">
        <button type="button" class="btn secondary" @click="app.closeModal()">取消</button>
        <button type="button" class="btn primary" @click="onSave">
          {{ editingGame ? "保存修改" : "创建并进入" }}
        </button>
      </div>
    </div>
  </div>
</template>
