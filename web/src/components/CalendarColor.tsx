import { Check } from 'lucide-react';

const swatches = [
  ['#fffcc4', 'Светло-жёлтый'],
  ['#aadcff', 'Голубой'],
  ['#d8edc2', 'Фисташковый'],
  ['#ffcedb', 'Розовый'],
  ['#d9d1ef', 'Сиреневый'],
  ['#ffdbba', 'Персиковый'],
  ['#bceee4', 'Мятный'],
  ['#ffdbda', 'Коралловый'],
];

export function nextColor(used: string[]) {
  return swatches.find(([hex]) => !used.includes(hex))?.[0] ?? swatches[1][0];
}

export function CalendarColor({ label, value, onChange }: {
  label: string;
  value: string;
  onChange: (color: string) => void;
}) {
  return <fieldset className="color-picker">
    <legend>{label}</legend>
    {swatches.map(([hex, name]) => (
      <button key={hex} type="button" aria-label={name} title={name} aria-pressed={value === hex}
        className={value === hex ? 'selected' : ''} style={{ backgroundColor: hex }} onClick={() => onChange(hex)}>
        {value === hex && <Check size={18} aria-hidden="true" />}
      </button>
    ))}
  </fieldset>;
}
