const emailPattern = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

export function requiredText(value: string, message: string): string | undefined {
  return value.trim() === '' ? message : undefined
}

export function emailProblem(value: string): string | undefined {
  if (value.trim() === '') return 'Enter your email address.'
  return emailPattern.test(value.trim()) ? undefined : 'Enter a valid email address, like name@example.com.'
}

export function newPasswordProblem(value: string): string | undefined {
  if (value === '') return 'Choose a password.'
  if (value.length < 8) return 'Use at least 8 characters.'
  if (value.length > 72) return 'Use 72 characters or fewer.'
  return undefined
}

export function safeNext(value: string | null): string {
  if (!value || !value.startsWith('/') || value.startsWith('//') || value.includes('\\')) return '/'
  return value
}
