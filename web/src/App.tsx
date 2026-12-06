import { useEffect, useState } from 'react';
import { AuthProvider } from './auth';
import { useAuth } from './useAuth';
import { AmendmentDetailPage } from './AmendmentDetailPage';
import { AmendmentsPage } from './AmendmentsPage';
import { OverviewPage } from './OverviewPage';
import { TraceCatalogPage } from './TraceCatalogPage';
import { LOCATION_CHANGE_EVENT } from './filters';

function LoadingScreen() {
  return <main className="auth-screen"><section className="auth-card" role="status" aria-live="polite"><p className="brand-mark" aria-hidden="true">R</p><p className="section-kicker">RECURSUS</p><h1>Verificando acesso</h1><p>Carregando sua sessão com segurança.</p><span className="loading-dot" aria-hidden="true" /></section></main>;
}

function LoginScreen({ status, error, onSignIn }: { status: 'signed-out' | 'misconfigured' | 'error'; error: string | null; onSignIn: () => void }) {
  const configured = status !== 'misconfigured';
  return (
    <main className="auth-screen">
      <section className="auth-card" aria-labelledby="login-title">
        <p className="brand-mark" aria-hidden="true">R</p>
        <p className="section-kicker">Plataforma de recursos públicos</p>
        <h1 id="login-title">Entrar no RECURSUS</h1>
        <p className="auth-description">Consulte valores, fontes e cobertura dos recursos disponíveis para o seu perfil.</p>
        {status === 'misconfigured' ? <p className="auth-notice" role="status">A autenticação da organização ainda não foi configurada. A equipe responsável precisa selecionar e configurar um provedor de identidade antes de liberar o acesso.</p> : <p className="auth-notice">O acesso é protegido pelo provedor de identidade da organização.</p>}
        {error && <p className="auth-error" role="alert">{error}</p>}
        <button className="button button--primary auth-submit" disabled={!configured} onClick={onSignIn}>Entrar com minha conta</button>
        <p className="auth-footnote">Os dados exibidos dependem das permissões de leitura concedidas à sua conta.</p>
      </section>
    </main>
  );
}

function useCurrentPath(): string {
  const [path, setPath] = useState(() => window.location.pathname);

  useEffect(() => {
    const update = () => setPath(window.location.pathname);
    window.addEventListener('popstate', update);
    window.addEventListener(LOCATION_CHANGE_EVENT, update);
    return () => {
      window.removeEventListener('popstate', update);
      window.removeEventListener(LOCATION_CHANGE_EVENT, update);
    };
  }, []);

  return path;
}

function statusScope(path: string): string {
  if (path === '/' || path === '/overview' || path === '/amendments' || path.startsWith('/amendments/')) return 'amendments';
  if (path === '/agreements' || path.startsWith('/agreements/')) return 'instruments';
  if (path === '/transfers' || path.startsWith('/transfers/')) return 'transfers';
  if (path === '/financial' || path.startsWith('/financial/')) return 'events';
  if (path === '/authors' || path.startsWith('/authors/')) return 'authors';
  return '';
}

function navigationHref(targetPath: string, currentPath: string, currentSearch: string): string {
  const params = new URLSearchParams(currentSearch);
  params.delete('cursor');
  if (statusScope(targetPath) !== statusScope(currentPath)) params.delete('status');
  const search = params.toString();
  return `${targetPath}${search ? `?${search}` : ''}`;
}

function DashboardShell({ children, currentPath, userName, onSignOut }: { children: React.ReactNode; currentPath: string; userName: string; onSignOut: () => void }) {
  const [currentSearch, setCurrentSearch] = useState(() => window.location.search);
  const overviewActive = currentPath === '/' || currentPath === '/overview';
  const amendmentsActive = currentPath.startsWith('/amendments');

  useEffect(() => {
    const updateSearch = () => setCurrentSearch(window.location.search);
    window.addEventListener('popstate', updateSearch);
    window.addEventListener(LOCATION_CHANGE_EVENT, updateSearch);
    return () => {
      window.removeEventListener('popstate', updateSearch);
      window.removeEventListener(LOCATION_CHANGE_EVENT, updateSearch);
    };
  }, []);

  return (
    <div className="app-frame">
      <a className="skip-link" href="#main-content">Pular para o conteúdo</a>
      <header className="topbar">
        <a className="brand-lockup" href={navigationHref('/overview', currentPath, currentSearch)}>
          <span className="brand-mark" aria-hidden="true">R</span>
          <span><strong>RECURSUS</strong><small>Recursos públicos</small></span>
        </a>
        <div className="topbar-tools">
          <span className="user-chip"><span className="user-avatar" aria-hidden="true">{userName.slice(0, 1).toUpperCase()}</span>{userName}</span>
          <button className="button button--quiet signout-button" onClick={onSignOut}>Sair</button>
        </div>
      </header>
      <div className="app-body">
        <aside className="sidebar" aria-label="Navegação principal">
          <p className="sidebar-label">Painel</p>
          <nav>
            <a className={`nav-link${overviewActive ? ' nav-link--active' : ''}`} href={navigationHref('/overview', currentPath, currentSearch)} aria-current={overviewActive ? 'page' : undefined}>
              <span className="nav-symbol" aria-hidden="true">⌂</span>Visão geral
            </a>
            <a className={`nav-link${amendmentsActive ? ' nav-link--active' : ''}`} href={navigationHref('/amendments', currentPath, currentSearch)} aria-current={amendmentsActive ? 'page' : undefined}>
              <span className="nav-symbol" aria-hidden="true">▤</span>Emendas
            </a>
            <a className={`nav-link${currentPath.startsWith('/agreements') ? ' nav-link--active' : ''}`} href={navigationHref('/agreements', currentPath, currentSearch)} aria-current={currentPath.startsWith('/agreements') ? 'page' : undefined}><span className="nav-symbol" aria-hidden="true">▣</span>Instrumentos</a>
            <a className={`nav-link${currentPath.startsWith('/transfers') ? ' nav-link--active' : ''}`} href={navigationHref('/transfers', currentPath, currentSearch)} aria-current={currentPath.startsWith('/transfers') ? 'page' : undefined}><span className="nav-symbol" aria-hidden="true">⇄</span>Transferências</a>
            <a className={`nav-link${currentPath.startsWith('/financial') ? ' nav-link--active' : ''}`} href={navigationHref('/financial', currentPath, currentSearch)} aria-current={currentPath.startsWith('/financial') ? 'page' : undefined}><span className="nav-symbol" aria-hidden="true">▥</span>Execução</a>
            <a className={`nav-link${currentPath.startsWith('/authors') ? ' nav-link--active' : ''}`} href={navigationHref('/authors', currentPath, currentSearch)} aria-current={currentPath.startsWith('/authors') ? 'page' : undefined}><span className="nav-symbol" aria-hidden="true">♙</span>Autores</a>
          </nav>
          <div className="sidebar-note"><span className="sidebar-note-mark" aria-hidden="true">i</span><p>Valores preservam o recorte, a cobertura e a origem informados pela API.</p></div>
        </aside>
        <main id="main-content" className="content-area" tabIndex={-1}>
          <div className="content-inner">{children}</div>
          <footer className="app-footer"><span>RECURSUS · consulta pública com proveniência</span><span>Valores em BRL quando informados</span></footer>
        </main>
      </div>
    </div>
  );
}

function DashboardApp() {
  const auth = useAuth();
  const currentPath = useCurrentPath();

  if (auth.status === 'checking') return <LoadingScreen />;
  if (auth.status !== 'signed-in' || !auth.user?.access_token) {
    return <LoginScreen status={auth.status === 'signed-in' ? 'error' : auth.status} error={auth.error} onSignIn={() => { void auth.login(); }} />;
  }

  const accessToken = auth.user.access_token;
  const userName = typeof auth.user.profile.name === 'string'
    ? auth.user.profile.name
    : typeof auth.user.profile.email === 'string'
      ? auth.user.profile.email
      : 'Conta conectada';
  const amendmentMatch = currentPath.match(/^\/amendments\/([^/]+)$/);
  const catalogMatch = currentPath.match(/^\/(agreements|transfers|financial|authors)(?:\/([^/]+))?$/);
  let page: React.ReactNode;
  if (amendmentMatch) {
    let amendmentId = amendmentMatch[1];
    try { amendmentId = decodeURIComponent(amendmentId); } catch { /* keep the encoded identifier for a safe 404 */ }
    page = <AmendmentDetailPage amendmentId={amendmentId} accessToken={accessToken} onSignIn={() => { void auth.login(); }} />;
  } else if (currentPath === '/amendments') {
    page = <AmendmentsPage accessToken={accessToken} onSignIn={() => { void auth.login(); }} />;
  } else if (catalogMatch) {
    const config = { agreements: 'instruments', transfers: 'transfers', financial: 'events', authors: 'authors' } as const;
    let resourceID = catalogMatch[2];
    if (resourceID) {
      try { resourceID = decodeURIComponent(resourceID); } catch { /* keep the encoded identifier for a safe 404 */ }
    }
    page = <TraceCatalogPage accessToken={accessToken} onSignIn={() => { void auth.login(); }} kind={config[catalogMatch[1] as keyof typeof config]} resourceID={resourceID} />;
  } else if (currentPath === '/sources') {
    page = <section className="state-panel state-panel--empty"><p className="section-kicker">Catálogo de fontes</p><h1>Fontes em preparação</h1><p>A visão geral mostra somente dados publicados pela API para o seu perfil.</p></section>;
  } else {
    page = <OverviewPage accessToken={accessToken} onSignIn={() => { void auth.login(); }} />;
  }

  return <DashboardShell currentPath={currentPath} userName={userName} onSignOut={() => { void auth.logout(); }}>{page}</DashboardShell>;
}

export function App() {
  return <AuthProvider><DashboardApp /></AuthProvider>;
}
