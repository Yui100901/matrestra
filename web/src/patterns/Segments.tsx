import s from './Segments.module.css'

type Props = { label: string; options: Record<string, string>; value: string; change: (value: string) => void }

export default function Segments({ label, options, value, change }: Props) {
  return <div className={s.segments} role="group" aria-label={label}>
    {Object.entries(options).map(([key, text]) => <button type="button" key={key} aria-pressed={value === key}
      onClick={() => change(key)}>{text}</button>)}
  </div>
}
