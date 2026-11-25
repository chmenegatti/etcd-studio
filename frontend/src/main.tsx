import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import * as AppService from "@bindings/service/appservice";
import { App } from "./App";
import "./index.css";

// Erros fora dos componentes também vão para o log do app.
window.addEventListener("error", (e) => {
  AppService.ReportError("window", e.message, e.error?.stack ?? "").catch(() => {});
});
window.addEventListener("unhandledrejection", (e) => {
  const r = e.reason;
  AppService.ReportError("promise", r?.message ?? String(r), r?.stack ?? "").catch(() => {});
});

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
