import React from 'react';

import { Button, InlineField, Input, Stack, Text } from '@grafana/ui';

import { PropsConfigEditor } from './ConfigEditor';
import { ClusterProbeResult } from './useClusterHealthProbe';
import { getValueFromEventItem } from './utils';

type Props = Pick<PropsConfigEditor, 'options' | 'onOptionsChange'> & {
  testingKey: string | null;
  probe: ClusterProbeResult | null;
  runClusterProbe: (key: string, target: 'primary' | 'remote', remoteIndex?: number) => void;
};

export const PrimaryClusterRow = (props: Props) => {
  const { options, onOptionsChange, testingKey, probe, runClusterProbe } = props;
  const readOnly = options.readOnly;
  const rowKey = 'primary';

  return (
    <Stack direction='column' gap={0.5}>
      <Stack direction='row' gap={1} alignItems='flex-start'>
        <InlineField
          label='Name'
          labelWidth={12}
          disabled={readOnly}
          tooltip='Shown as vl_cluster (and related labels) for rows from the main HTTP URL. Leave empty to use the default name "primary".'
        >
          <Input
            width={20}
            placeholder='primary'
            value={options.jsonData.primaryClusterName ?? ''}
            onChange={(e) => {
              const v = getValueFromEventItem(e).trim();
              onOptionsChange({
                ...options,
                jsonData: {
                  ...options.jsonData,
                  primaryClusterName: v === '' ? undefined : v,
                },
              });
            }}
            disabled={readOnly}
          />
        </InlineField>
        <InlineField
          label='URL'
          labelWidth={8}
          disabled={readOnly}
          grow
          tooltip='Primary VictoriaLogs base URL for this data source (replaces the default URL field below).'
        >
          <Input
            width={50}
            placeholder='http://localhost:9428'
            value={options.url ?? ''}
            onChange={(e) => {
              onOptionsChange({
                ...options,
                url: getValueFromEventItem(e),
              });
            }}
            disabled={readOnly}
          />
        </InlineField>
        <Button
          type='button'
          variant='secondary'
          icon={testingKey === rowKey ? undefined : 'heart'}
          disabled={readOnly || testingKey !== null}
          onClick={() => runClusterProbe(rowKey, 'primary')}
        >
          {testingKey === rowKey ? 'Testing…' : 'Test'}
        </Button>
      </Stack>
      {probe?.key === rowKey && (
        <Text variant='bodySmall' color={probe.ok ? 'success' : 'error'}>
          {probe.text}
        </Text>
      )}
    </Stack>
  );
};
