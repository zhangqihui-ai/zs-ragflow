import { StrictMode, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { AuthPage } from "./auth-page";
import { isPublicWorkspaceRoute, sourceRedirect } from "./library-routes";
import { LoginPath, loginUrl, readSession } from "./session";
import "./styles.css";
import "./form-controls.css";

const path = window.location.pathname.replace(/\/+$/, "");
const redirect = sourceRedirect(path);
if (redirect) history.replaceState(history.state, "", redirect + location.search + location.hash);
const legacyLogin = path === "/login-next";
const authRoute = path === LoginPath || legacyLogin || path === "/logout";

function mount(page: ReactNode) {
  createRoot(document.getElementById("root")!).render(<StrictMode>{page}</StrictMode>);
}

if (!path && !readSession()) {
  window.location.replace(loginUrl());
} else if (isPublicWorkspaceRoute(path)) {
  void import("./settings/content");
} else if (authRoute) {
  if (legacyLogin)
    history.replaceState(history.state, "", LoginPath + location.search + location.hash);
  mount(<AuthPage logout={path === "/logout"} />);
} else {
  void import("./app").then(({ App }) => mount(<App />));
}
