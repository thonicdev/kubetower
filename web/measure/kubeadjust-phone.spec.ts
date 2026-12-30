import { phoneList } from './phone-list';

for (const scene of ['extra-kubeadjust', 'extra-kubeadjust-many']) phoneList({ scene, rows: '[data-namespace-card]' });
