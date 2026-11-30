import { afterEach, describe, expect, it } from 'vitest';

import type { ListPage } from '../../api';
import {
  columnMemory,
  forgetColumns,
  forgetField,
  rememberField,
  rememberLabel,
  rememberPlace,
  resetColumnMemory,
  withRemembered,
} from './columnMemory';

/**
 * #232 where the console keeps no preferences: the custom columns and every
 * column's heading in this browser, with the server store's semantics - a
 * custom column goes before Age in an arranged table, a reset keeps the custom
 * columns and their headings, and a removal forgets everything kept against it.
 */

const ENV = { render: 'count', path: '.spec.template.spec.containers[*].env' };
const ENV_KEY = `f:count:${ENV.path}`;

function column(key: string, label: string, order: number) {
  return {
    key,
    label,
    visible: true,
    order,
    sortable: true,
    secondary: false,
    gauged: false,
    copyable: false,
    prose: false,
    filterable: false,
    role: 'other' as const,
  };
}

const page: ListPage = {
  kind: 'deployments',
  label: 'Deployments',
  namespaced: true,
  count: 0,
  rows: [],
  columns: [column('name-0', 'Name', 0), column('image-1', 'Image', 1), column('age-2', 'Age', 2), column(ENV_KEY, 'env', 3)],
};

afterEach(() => {
  resetColumnMemory();
  localStorage.clear();
});

describe('custom columns and headings in this browser', () => {
  it('keeps a custom column with its heading, offered back as its own', () => {
    rememberField('deployments', ENV, 'Env', 'age-2');
    expect(columnMemory().kinds.deployments?.fields).toEqual([ENV]);
    const drawn = withRemembered(page, 'deployments', columnMemory());
    const env = drawn.columns.find((one) => one.key === ENV_KEY);
    expect(env?.label).toBe('Env');
    expect(env?.original).toBe('env');
    // A custom column and its heading are not an arrangement: nothing to reset.
    expect(drawn.columnsCustomised).toBe(false);
  });

  it('puts a new custom column before Age in a table this browser arranged', () => {
    rememberPlace('deployments', ['name-0', 'image-1', 'age-2'], 'image-1', 'name-0', 'before');
    rememberField('deployments', ENV, '', 'age-2');
    expect(columnMemory().kinds.deployments?.order).toEqual(['image-1', 'name-0', ENV_KEY, 'age-2']);
  });

  it('renames any column, and an empty name or its own is its own again', () => {
    rememberLabel('deployments', 'image-1', '  Images ', 'Image');
    let image = withRemembered(page, 'deployments', columnMemory()).columns.find((one) => one.key === 'image-1');
    expect(image?.label).toBe('Images');
    expect(image?.original).toBe('Image');
    expect(withRemembered(page, 'deployments', columnMemory()).columnsCustomised).toBe(true);

    rememberLabel('deployments', 'image-1', 'Image', 'Image');
    image = withRemembered(page, 'deployments', columnMemory()).columns.find((one) => one.key === 'image-1');
    expect(image?.label).toBe('Image');
    expect(image?.original).toBeUndefined();

    rememberLabel('deployments', 'x.events.warnings', 'Warnings');
    rememberLabel('deployments', 'x.events.warnings', undefined);
    expect(columnMemory().kinds.deployments).toBeUndefined();
  });

  it('keeps the custom columns and their headings through a reset', () => {
    rememberField('deployments', ENV, 'Env');
    rememberLabel('deployments', 'image-1', 'Images', 'Image');
    forgetColumns('deployments');
    const kept = columnMemory().kinds.deployments;
    expect(kept?.fields).toEqual([ENV]);
    expect(kept?.labels).toEqual({ [ENV_KEY]: 'Env' });
  });

  it('forgets everything kept against a removed custom column', () => {
    rememberPlace('deployments', ['name-0', 'image-1', 'age-2'], 'image-1', 'name-0', 'before');
    rememberField('deployments', ENV, 'Env', 'age-2');
    forgetField('deployments', ENV_KEY);
    const kept = columnMemory().kinds.deployments;
    expect(kept?.fields).toEqual([]);
    expect(kept?.labels).toEqual({});
    expect(kept?.order).toEqual(['image-1', 'name-0', 'age-2']);
  });

  it('reads back what it wrote after a reload, and drops what it could not have', () => {
    rememberField('deployments', ENV, 'Env');
    localStorage.setItem(
      'kubetower.columns',
      JSON.stringify({
        kinds: {
          deployments: { fields: [ENV, { render: 3 }], labels: { [ENV_KEY]: 'Env', bad: 7 } },
        },
      }),
    );
    resetColumnMemory();
    expect(columnMemory().kinds.deployments).toEqual({ fields: [ENV], labels: { [ENV_KEY]: 'Env' } });
  });
});
