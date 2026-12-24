import { Search } from "lucide-react";
import type { ChangeEvent, KeyboardEvent } from "react";

export function PickerSearch({
  placeholder,
  value,
  onChange,
}: {
  placeholder: string;
  value: string;
  onChange: (text: string) => void;
}) {
  function filter(event: ChangeEvent<HTMLInputElement>) {
    onChange(event.currentTarget.value);
  }
  function preventSubmit(event: KeyboardEvent<HTMLInputElement>) {
    if (event.key === "Enter") event.preventDefault();
  }
  return (
    <div className="form-field">
      <Search size={14} aria-hidden="true" />
      <input
        type="search"
        aria-label={placeholder}
        placeholder={placeholder}
        value={value}
        onChange={filter}
        onKeyDown={preventSubmit}
      />
    </div>
  );
}
