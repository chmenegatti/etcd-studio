import { Component, type ReactNode } from "react";
import { AlertTriangle } from "lucide-react";
import * as AppService from "@bindings/service/appservice";
import { t } from "@/stores/settings";
import { Button } from "@/components/ui/button";

interface Props {
  source: string;
  children: ReactNode;
}

/** Isola falhas de uma área da interface e registra o erro no log do app. */
export class ErrorBoundary extends Component<Props, { failed: boolean }> {
  state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  componentDidCatch(error: Error) {
    AppService.ReportError(this.props.source, error.message, error.stack ?? "").catch(() => {});
  }

  render() {
    if (!this.state.failed) return this.props.children;
    return (
      <div className="flex h-full flex-col items-center justify-center gap-3 text-muted">
        <AlertTriangle className="h-6 w-6 text-warning" />
        <p>{t("error.boundary")}</p>
        <Button onClick={() => this.setState({ failed: false })}>{t("error.retry")}</Button>
      </div>
    );
  }
}
