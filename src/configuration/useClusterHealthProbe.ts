import { useCallback, useState } from 'react';

import { getBackendSrv } from '@grafana/runtime';

type ClusterHealthJSON = {
  status: string;
  name?: string;
  url?: string;
  message?: string;
};

export type ClusterProbeResult = { key: string; ok: boolean; text: string };

export function useClusterHealthProbe(datasourceUid: string | undefined) {
  const [testingKey, setTestingKey] = useState<string | null>(null);
  const [probe, setProbe] = useState<ClusterProbeResult | null>(null);

  const runClusterProbe = useCallback(
    async (key: string, target: 'primary' | 'remote', remoteIndex?: number) => {
      if (!datasourceUid) {
        setProbe({
          key,
          ok: false,
          text: 'Save the data source first to test cluster connectivity.',
        });
        return;
      }
      setTestingKey(key);
      setProbe(null);
      try {
        const params: Record<string, string | number> =
          target === 'primary' ? { target: 'primary' } : { target: 'remote', index: remoteIndex ?? 0 };
        const data = await getBackendSrv().request<ClusterHealthJSON>({
          url: `/api/datasources/uid/${datasourceUid}/resources/cluster-health`,
          method: 'GET',
          params,
        });
        if (data.status === 'ok') {
          setProbe({ key, ok: true, text: `OK — ${data.name ?? ''} (${data.url ?? ''})` });
        } else {
          setProbe({
            key,
            ok: false,
            text: data.message ? `${data.name ?? 'cluster'}: ${data.message}` : 'Check failed',
          });
        }
      } catch (err: unknown) {
        const msg = err instanceof Error ? err.message : 'Request failed';
        setProbe({ key, ok: false, text: msg });
      } finally {
        setTestingKey(null);
      }
    },
    [datasourceUid]
  );

  return { testingKey, probe, runClusterProbe };
}
