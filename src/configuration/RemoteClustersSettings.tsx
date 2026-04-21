import React from 'react';

import { Button, InlineField, InlineSwitch, Input, Stack, Text } from '@grafana/ui';

import { RemoteCluster } from '../types';

import { PropsConfigEditor } from './ConfigEditor';
import { ClusterProbeResult } from './useClusterHealthProbe';
import { getValueFromEventItem } from './utils';

type ClusterHealthProps = {
  testingKey: string | null;
  probe: ClusterProbeResult | null;
  runClusterProbe: (key: string, target: 'primary' | 'remote', remoteIndex?: number) => void;
};

type Props = PropsConfigEditor & ClusterHealthProps;

export const RemoteClustersSettings = (props: Props) => {
  const { options, onOptionsChange, testingKey, probe, runClusterProbe } = props;
  const clusters = options.jsonData.remoteClusters ?? [];
  const readOnly = options.readOnly;

  const setClusters = (next: RemoteCluster[]) => {
    onOptionsChange({
      ...options,
      jsonData: {
        ...options.jsonData,
        remoteClusters: next.length > 0 ? next : undefined,
      },
    });
  };

  const updateRow = (index: number, patch: Partial<RemoteCluster>) => {
    const next = clusters.map((c, i) => (i === index ? { ...c, ...patch } : c));
    setClusters(next);
  };

  return (
    <Stack direction='column' gap={2}>
      <div>
        <Text variant='h4'>Federated VictoriaLogs clusters</Text>
        <Text variant='bodySmall' color='disabled' element='p'>
          The main HTTP URL (in the Name | URL | Test row under the HTTP heading) is always queried as the primary
          cluster. Add rows here to merge instant log results and Explore logs volume (hits) from more VictoriaLogs
          endpoints. Stream filters and query builder field value suggestions merge hits across clusters. Use Test to
          verify each cluster responds on VictoriaLogs <code>/health</code> (uses the saved configuration — save
          changes before testing new URLs). Live tail uses the primary cluster only.
        </Text>
      </div>

      {clusters.map((row, index) => {
        const rowKey = `remote-${index}`;
        return (
          <Stack key={index} direction='column' gap={0.5}>
            <Stack direction='row' gap={1} alignItems='flex-start'>
              <InlineField label='Name' labelWidth={12} disabled={readOnly}>
                <Input
                  width={20}
                  placeholder='e.g. dc-east'
                  value={row.name}
                  onChange={(e) => updateRow(index, { name: getValueFromEventItem(e) })}
                  disabled={readOnly}
                />
              </InlineField>
              <InlineField label='URL' labelWidth={8} disabled={readOnly} grow>
                <Input
                  width={50}
                  placeholder='http://victorialogs-other:9428'
                  value={row.url}
                  onChange={(e) => updateRow(index, { url: getValueFromEventItem(e) })}
                  disabled={readOnly}
                />
              </InlineField>
              <Button
                type='button'
                variant='secondary'
                icon={testingKey === rowKey ? undefined : 'heart'}
                disabled={readOnly || testingKey !== null}
                onClick={() => runClusterProbe(rowKey, 'remote', index)}
              >
                {testingKey === rowKey ? 'Testing…' : 'Test'}
              </Button>
              <Button
                variant='destructive'
                fill='outline'
                icon='trash-alt'
                disabled={readOnly}
                onClick={() => setClusters(clusters.filter((_, i) => i !== index))}
              >
                Remove
              </Button>
            </Stack>
            {probe?.key === rowKey && (
              <Text variant='bodySmall' color={probe.ok ? 'success' : 'error'}>
                {probe.text}
              </Text>
            )}
          </Stack>
        );
      })}

      <div>
        <Button
          variant='secondary'
          icon='plus'
          disabled={readOnly}
          onClick={() => setClusters([...clusters, { name: '', url: '' }])}
        >
          Add cluster
        </Button>
      </div>

      <InlineField
        label='Allow partial federated results'
        labelWidth={34}
        tooltip='If enabled, failing clusters yield a warning but successful clusters still return data. If disabled, any cluster error fails the whole query.'
      >
        <InlineSwitch
          value={options.jsonData.federatedPartialOk === true}
          disabled={readOnly}
          onChange={(e) =>
            onOptionsChange({
              ...options,
              jsonData: {
                ...options.jsonData,
                federatedPartialOk: e.currentTarget.checked || undefined,
              },
            })
          }
        />
      </InlineField>
    </Stack>
  );
};
