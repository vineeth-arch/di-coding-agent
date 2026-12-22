export const BROWSER_PROFILE_CHANNELS = {
  list: 'jaz:browser-profile-list',
  import: 'jaz:browser-profile-import',
  bitwardenStatus: 'jaz:bitwarden-status',
  bitwardenImport: 'jaz:bitwarden-import',
}

export type BrowserProfile = {
  id: string
  browser: string
  name: string
  cookies: boolean
  passwords: boolean
}

export type BrowserImportSelection = {
  cookies: boolean
  passwords: boolean
}

export type BrowserImportCount = {
  imported: number
  failed: number
  skipped?: number
  error?: string
}

export type BrowserImportResult = {
  cookies?: BrowserImportCount
  passwords?: BrowserImportCount
}

export type BitwardenStatus = {
  installed: boolean
  status: 'unlocked' | 'locked' | 'unauthenticated' | 'unavailable'
  email?: string
}

export type BitwardenImportInput = {
  masterPassword?: string
  fileContent?: string
  fileType?: 'json' | 'csv'
}

export interface BrowserProfileAPI {
  list(): Promise<BrowserProfile[]>
  import(profileId: string, selection: BrowserImportSelection): Promise<BrowserImportResult>
  bitwardenStatus(): Promise<BitwardenStatus>
  importBitwarden(input: BitwardenImportInput): Promise<BrowserImportCount>
}
