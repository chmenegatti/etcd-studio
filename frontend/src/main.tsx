import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import * as AppService from "@bindings/service/appservice";
import { App } from "./App";
import { DetachedApp } from "./DetachedApp";
import "./index.css";
import "./features/schemas/text"; // registra o detalhe legível de schema_invalid

// Erros fora dos componentes também vão para o log do app.
window.addEventListener("error", (e) => {
  AppService.ReportError("window", e.message, e.error?.stack ?? "").catch(() => {});
});
window.addEventListener("unhandledrejection", (e) => {
  const r = e.reason;
  AppService.ReportError("promise", r?.message ?? String(r), r?.stack ?? "").catch(() => {});
});

// Janela destacada (vários monitores): ?detached=<aba>&win=<nome>
const params = new URLSearchParams(location.search);
const detached = params.get("detached");

createRoot(document.getElementById("root")!).render(
  <StrictMode>{detached ? <DetachedApp spec={detached} win={params.get("win") ?? ""} /> : <App />}</StrictMode>,
);
