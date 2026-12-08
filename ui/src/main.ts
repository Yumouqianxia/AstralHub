import { createApp } from "vue";
import { createPinia } from "pinia";
import App from "./App.vue";
import "./styles/tokens.css";
import "./styles/base.css";
import "./styles/primitives.css";
import "./styles/layout.css";

const app = createApp(App);
app.use(createPinia());
app.mount("#app");
