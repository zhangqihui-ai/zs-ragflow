import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { isDatasetContentRoute, parsedChunksPath } from '../dataset-routes';
import { libraryPage } from '../library-routes';
import { isSettingsRoute } from './routes';

export function isWorkspaceRoute(path: string) {
  return isSettingsRoute(path) || isDatasetContentRoute(path) || Boolean(libraryPage(path));
}

export function WorkspaceFrame({ initial, path, title, onNavigate, onDatasetTitle, trackLoading = false }: {
  initial: string;
  path?: string;
  title: string;
  onNavigate?: (path: string) => void;
  onDatasetTitle?: (title: { id: string; name: string }) => void;
  trackLoading?: boolean;
}) {
  const frame = useRef<HTMLIFrameElement>(null);
  const readyObserver = useRef<MutationObserver>();
  const readyRef = useRef(false);
  const lastReportedPath = useRef(initial);
  const [source, setSource] = useState({ path: initial, revision: 0 });
  const [focused, setFocused] = useState(false);
  const [ready, setReady] = useState(false);
  const [timedOut, setTimedOut] = useState(false);

  useEffect(() => () => readyObserver.current?.disconnect(), []);

  useEffect(() => {
    if (!trackLoading || ready) return;
    const timer = window.setTimeout(() => {
      setTimedOut(true);
    }, 12000);
    return () => window.clearTimeout(timer);
  }, [trackLoading, ready, source.revision]);

  function loadFrame(nextPath: string) {
    readyObserver.current?.disconnect();
    readyRef.current = false;
    lastReportedPath.current = nextPath;
    setFocused(false);
    setReady(false);
    setTimedOut(false);
    setSource((previous) => ({ path: nextPath, revision: previous.revision + 1 }));
  }

  function navigateFrame(nextPath: string) {
    if (nextPath === lastReportedPath.current) return;
    if (nextPath.split('?')[0] !== parsedChunksPath) setFocused(false);
    if (readyRef.current && frame.current?.contentWindow) {
      lastReportedPath.current = nextPath;
      frame.current.contentWindow.postMessage({ type: 'zs-navigate', path: nextPath }, location.origin);
      return;
    }
    loadFrame(nextPath);
  }

  useEffect(() => {
    if (path) navigateFrame(path);
  }, [path]);

  useLayoutEffect(() => {
    function onRoute(event: MessageEvent) {
      if (event.origin !== location.origin || event.source !== frame.current?.contentWindow) return;
      const { type, path, id, name } = event.data ?? {};
      if (type === 'zs-chunk-focus') {
        setFocused(location.pathname === parsedChunksPath && event.data.focused === true);
        return;
      }
      if (type === 'zs-dataset-title' && typeof id === 'string' && typeof name === 'string') {
        onDatasetTitle?.({ id, name });
        return;
      }
      if (type === 'zs-workspace-ready') {
        readyRef.current = true;
        setReady(true);
        return;
      }
      if (type !== 'zs-workspace-route' || typeof path !== 'string') return;
      const pathname = path.split('?')[0];
      if (!isWorkspaceRoute(pathname)) return;
      if (pathname !== parsedChunksPath) setFocused(false);
      lastReportedPath.current = path;
      if (location.pathname + location.search !== path) history.pushState(null, '', path);
      onNavigate?.(path);
    }

    function onBack() {
      const path = location.pathname.replace(/\/+$/, '');
      if (!path || path === '/datasets') return;
      if (!isWorkspaceRoute(path)) {
        location.reload();
        return;
      }
      const fullPath = location.pathname + location.search;
      onNavigate?.(fullPath);
      navigateFrame(fullPath);
    }

    window.addEventListener('message', onRoute);
    window.addEventListener('popstate', onBack);
    if (frame.current?.contentDocument?.documentElement?.dataset.workspaceReady === 'true') {
      readyRef.current = true;
      setReady(true);
    }
    return () => {
      window.removeEventListener('message', onRoute);
      window.removeEventListener('popstate', onBack);
    };
  }, [onNavigate, onDatasetTitle]);

  const params = new URLSearchParams({ path: source.path });
  if (source.revision) params.set('reload', String(source.revision));
  const content = <iframe key={source.revision} ref={frame} className="settings-frame" title={title}
    onLoad={(event) => {
      readyObserver.current?.disconnect();
      const root = event.currentTarget.contentDocument?.documentElement;
      if (!root) return;
      if (root.dataset.workspaceReady === 'true') {
        readyRef.current = true;
        setReady(true);
        return;
      }
      const observer = new MutationObserver(() => {
        if (root.dataset.workspaceReady !== 'true') return;
        observer.disconnect();
        readyRef.current = true;
        setReady(true);
      });
      observer.observe(root, { attributeFilter: ['data-workspace-ready'] });
      readyObserver.current = observer;
    }}
    src={'/settings-content.html?' + params} />;
  if (!trackLoading) return content;

  return (
    <>
      {!ready && timedOut && (
        <p className="workspace-frame-status" role="alert">
          页面加载超时。 <button type="button" className="button" onClick={() => loadFrame(location.pathname + location.search)}>重试</button>
        </p>
      )}
      <main className="workspace-frame-container" data-chunk-focus={focused}>{content}</main>
    </>
  );
}
