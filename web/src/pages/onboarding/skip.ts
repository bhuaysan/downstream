const key = 'downstream.onboarding'

// The setup is offered once per browser session: offering or skipping it is
// remembered in sessionStorage, which a new session starts empty. Storage
// can be blocked; then the flow is simply offered again on the next load.

export function setupWasOffered(): boolean {
  try {
    return sessionStorage.getItem(key) !== null
  } catch {
    // Storage is blocked: treat it as not offered.
    return false
  }
}

export function rememberSetup(value: 'offered' | 'skipped'): void {
  try {
    sessionStorage.setItem(key, value)
  } catch {
    // Storage is blocked: the flow is offered again on the next load.
  }
}
