// The runtime bridge can return plain JSON without constructing the generated model.
export function historyWarningMessage(warning: unknown): string {
  return warning && typeof warning === 'object' && 'message' in warning && typeof warning.message === 'string'
    ? warning.message : ''
}
