import { Component, type ReactNode } from 'react';
import i18n from './i18n/i18n';
import { ErrorPage } from './RouteErrorView';

interface ErrorBoundaryProps {
  children: ReactNode;
}

interface ErrorBoundaryState {
  hasError: boolean;
}

export class ErrorBoundary extends Component<ErrorBoundaryProps, ErrorBoundaryState> {
  state: ErrorBoundaryState = { hasError: false };

  static getDerivedStateFromError(): ErrorBoundaryState {
    return { hasError: true };
  }

  // D-13: no componentDidCatch telemetry override — there is no backend error
  // sink yet. getDerivedStateFromError swaps in the themed fallback below,
  // replacing the white-screen-of-death.

  render(): ReactNode {
    if (this.state.hasError) {
      return (
        <ErrorPage title={i18n.t('errorBoundary.title')} hint={i18n.t('errorBoundary.action')} />
      );
    }
    return this.props.children;
  }
}
