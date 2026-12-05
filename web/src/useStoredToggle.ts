import { useState } from "react"

// useStoredToggle is a boolean kept in localStorage under key, so it survives reloads.
export function useStoredToggle(key: string, initial: boolean): [boolean, (v: boolean) => void] {
  const [value, setValue] = useState(() => {
    const stored = localStorage.getItem(key)
    return stored === null ? initial : stored === "true"
  })
  const set = (v: boolean) => {
    localStorage.setItem(key, String(v))
    setValue(v)
  }
  return [value, set]
}

// useStoredString is a string kept in localStorage under key, so it survives reloads.
export function useStoredString(key: string, initial: string): [string, (v: string) => void] {
  const [value, setValue] = useState(() => localStorage.getItem(key) ?? initial)
  const set = (v: string) => {
    localStorage.setItem(key, v)
    setValue(v)
  }
  return [value, set]
}

// useStoredList is a list of strings kept in localStorage under key as JSON; a value that does not parse counts as empty.
export function useStoredList(key: string): [string[], (v: string[]) => void] {
  const [value, setValue] = useState<string[]>(() => {
    try {
      const v: unknown = JSON.parse(localStorage.getItem(key) ?? "[]")
      return Array.isArray(v) ? v.filter((x) => typeof x === "string") : []
    } catch {
      return []
    }
  })
  const set = (v: string[]) => {
    localStorage.setItem(key, JSON.stringify(v))
    setValue(v)
  }
  return [value, set]
}
