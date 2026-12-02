import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "@fontsource/source-code-pro/400.css";
import "@fontsource/source-code-pro/600.css";
import "@fontsource/source-code-pro/700.css";
import "./styles.css";
import { App } from "./App";
import { sessionToken } from "./api";
import { ErrorBoundary } from "./crash";
import { errorParts, installErrorReporting, plainCrash, report } from "./crashreport";

installErrorReporting(window);

const root = document.getElementById("root")!;
createRoot(root, {
  // Reached only when the crash screen itself threw: plain text, no React.
  onUncaughtError(error, info) {
    console.error(error);
    const p = errorParts(error);
    plainCrash(root, report({ kind: "render", message: p.message, stack: p.stack, componentStack: info.componentStack ?? undefined }).text);
  },
}).render(
  <StrictMode>
    <ErrorBoundary>
      <App token={sessionToken()} />
    </ErrorBoundary>
  </StrictMode>,
);
