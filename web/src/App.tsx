import { useEffect, useState } from 'react';

type ApiStatus = 'checking' | 'available' | 'unavailable';

const statusLabels: Record<ApiStatus, string> = {
  checking: 'Verificando',
  available: 'Disponível',
  unavailable: 'Indisponível',
};

export function App() {
  const [apiStatus, setApiStatus] = useState<ApiStatus>('checking');

  useEffect(() => {
    let mounted = true;

    void fetch('/api/healthz')
      .then((response) => {
        if (mounted) setApiStatus(response.ok ? 'available' : 'unavailable');
      })
      .catch(() => {
        if (mounted) setApiStatus('unavailable');
      });

    return () => {
      mounted = false;
    };
  }, []);

  return (
    <main>
      <p className="eyebrow">Fundação do projeto</p>
      <h1>RECURSUS</h1>
      <p>Ambiente de desenvolvimento pronto para os próximos módulos.</p>
      <dl>
        <div>
          <dt>API</dt>
          <dd role="status">{statusLabels[apiStatus]}</dd>
        </div>
      </dl>
    </main>
  );
}
