import { describe, expect, it } from 'vitest';

import type { Reason } from './data';
import { leadReason, mainReason, orderedReasons } from './reasons';

const r = (category: Reason['category'], text: string, nodes = 1): Reason => ({ category, text, nodes });
const CP = r('taints', 'node(s) had untolerated taint {node-role.kubernetes.io/control-plane: }');

describe('the reason a row leads with', () => {
  it('puts the control-plane taint after the reason that blocks the pod', () => {
    const mem = r('resources', 'Insufficient memory', 3);
    expect(leadReason([CP, mem])).toBe(mem);
    expect(orderedReasons([CP, mem])).toEqual([mem, CP]);
  });

  it('orders resources, selector, affinity, spread, volumes, then the rest', () => {
    const list = [CP, r('volumes', 'v'), r('spread', 's'), r('other', 'o'), r('podAffinity', 'p'), r('nodeAffinity', 'n'), r('resources', 'r')];
    expect(orderedReasons(list).map((x) => x.category)).toEqual(['resources', 'nodeAffinity', 'podAffinity', 'spread', 'volumes', 'other', 'taints']);
  });

  it('keeps a taint that is the only reason, and another taint in place', () => {
    expect(leadReason([CP])).toBe(CP);
    const mine = r('taints', 'node(s) had untolerated taint {gpu: true}');
    expect(orderedReasons([mine, CP])).toEqual([mine, CP]);
    expect(leadReason(null)).toBeUndefined();
  });
});

describe('the reason of the category a pod is filed under', () => {
  const of = (main: Reason['category'], ...reasons: Reason[]) => mainReason({ main, verdict: { total: 12, reasons } })?.text;

  it('is the one of that category which refused the most nodes, all of them where it has no count', () => {
    const [few, many, all] = [r('volumes', 'few', 2), r('volumes', 'many', 6), r('volumes', 'all', -1)];
    expect(of('volumes', r('resources', 'cpu', 4), few, many)).toBe('many');
    expect(of('volumes', many, all, few)).toBe('all');
  });

  it('is another taint before the control-plane one, whatever each refused, and that one where it is alone', () => {
    const cp = { ...CP, nodes: 3 };
    expect(of('taints', cp, r('taints', 'gpu', 1))).toBe('gpu');
    expect(of('taints', cp)).toBe(CP.text);
  });

  it('is the one a row leads with where none is of that category', () => {
    expect(of('other', CP, r('resources', 'cpu', 4))).toBe('cpu');
  });
});
