// MoneyInput: an amount field that accepts "24k", "1.5m" or "24 000", shows
// the grouped value when not focused, and a currency picker beside it.
// Enter or blur commits; an unreadable amount keeps the old value and says
// why under the field.

import { useEffect, useId, useState } from "react";

import { CURRENCIES, formatNumber, parseAmount } from "./money";
import type { Money } from "./types";

export interface MoneyInputProps {
  value: Money;
  onChange: (v: Money) => void;
  label: string;
  currencies?: readonly string[];
  disabled?: boolean;
  autoFocus?: boolean;
  onCancel?: () => void;
}

export function MoneyInput({ value, onChange, label, currencies = CURRENCIES, disabled, autoFocus, onCancel }: MoneyInputProps) {
  const [text, setText] = useState(value.amount === null ? "" : formatNumber(value.amount));
  const [error, setError] = useState(false);
  const errId = useId();
  useEffect(() => {
    setText(value.amount === null ? "" : formatNumber(value.amount));
  }, [value.amount]);

  const commit = () => {
    if (text.trim() === "") {
      setError(false);
      if (value.amount !== null) {
        onChange({ ...value, amount: null });
      }
      return;
    }
    const n = parseAmount(text);
    if (n === null) {
      setError(true);
      return;
    }
    setError(false);
    setText(formatNumber(n));
    if (n !== value.amount) {
      onChange({ ...value, amount: n });
    }
  };

  const list = currencies.includes(value.currency) ? currencies : [value.currency, ...currencies];
  return (
    <span className={`ui-money${error ? " ui-invalid" : ""}`}>
      <input
        className="ui-input ui-tnum ui-money-amount"
        inputMode="decimal"
        aria-label={`${label}, amount`}
        aria-invalid={error || undefined}
        aria-describedby={error ? errId : undefined}
        value={text}
        disabled={disabled}
        autoFocus={autoFocus}
        onChange={(e) => setText(e.target.value)}
        onBlur={commit}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            commit();
          } else if (e.key === "Escape") {
            setText(value.amount === null ? "" : formatNumber(value.amount));
            setError(false);
            onCancel?.();
          }
        }}
        placeholder="0"
      />
      <select className="ui-money-cur" aria-label={`${label}, currency`} value={value.currency} disabled={disabled} onChange={(e) => onChange({ ...value, currency: e.target.value })}>
        {list.map((c) => (
          <option key={c} value={c}>
            {c}
          </option>
        ))}
      </select>
      {error && (
        <span id={errId} className="ui-field-error">
          Type a number such as 24000, 24 000 or 24k.
        </span>
      )}
    </span>
  );
}
