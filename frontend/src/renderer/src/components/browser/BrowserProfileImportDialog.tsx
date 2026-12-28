import { useEffect, useRef, useState } from 'react'
import { Cookie, KeyRound, LoaderCircle, Upload } from 'lucide-react'
import { Button } from '@/components/ui/Button'
import { Input } from '@/components/ui/Input'
import { Modal } from '@/components/ui/Modal'
import { Switch } from '@/components/ui/Switch'
import type { BitwardenStatus, BrowserImportResult, BrowserProfile, BrowserProfileAPI } from '@shared/browserProfile'

const BITWARDEN_ID = '__bitwarden__'

export function BrowserProfileImportDialog({ api, initialPasswords = true, onClose }: {
  api: BrowserProfileAPI
  initialPasswords?: boolean
  onClose: () => void
}) {
  const [profiles, setProfiles] = useState<BrowserProfile[]>([])
  const [profileId, setProfileId] = useState('')
  const [cookies, setCookies] = useState(true)
  const [passwords, setPasswords] = useState(initialPasswords)
  const [loading, setLoading] = useState(true)
  const [importing, setImporting] = useState(false)
  const [error, setError] = useState('')
  const [result, setResult] = useState<BrowserImportResult>()
  const [bwStatus, setBwStatus] = useState<BitwardenStatus>()
  const [masterPassword, setMasterPassword] = useState('')
  const fileInputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    let cancelled = false
    void Promise.all([
      api.list().catch((err: Error) => {
        if (!cancelled) setError(err.message)
        return [] as BrowserProfile[]
      }),
      api.bitwardenStatus?.().catch(() => undefined),
    ]).then(([loadedProfiles, bw]) => {
      if (!cancelled) {
        setProfiles(loadedProfiles)
        setProfileId(loadedProfiles[0]?.id ?? BITWARDEN_ID)
        setBwStatus(bw)
        setLoading(false)
      }
    })
    return () => {
      cancelled = true
    }
  }, [api])

  const isBitwarden = profileId === BITWARDEN_ID
  const profile = profiles.find((entry) => entry.id === profileId)
  const selection = { cookies: cookies && Boolean(profile?.cookies), passwords: passwords && Boolean(profile?.passwords) }
  const complete = result && Object.values(result).every((count) => !count.failed && !count.error)

  const startImport = async () => {
    setImporting(true)
    setError('')
    setResult(undefined)
    try {
      if (isBitwarden) {
        const count = await api.importBitwarden({ masterPassword: masterPassword || undefined })
        setResult({ passwords: count })
        setMasterPassword('')
      } else {
        setResult(await api.import(profileId, selection))
      }
    } catch (error) {
      setError(error instanceof Error ? error.message : 'Import failed. Try again.')
    } finally {
      setImporting(false)
    }
  }

  const handleBitwardenFile = async (file: File) => {
    setImporting(true)
    setError('')
    setResult(undefined)
    try {
      const fileContent = await file.text()
      const fileType = file.name.toLowerCase().endsWith('.csv') ? 'csv' : 'json'
      const count = await api.importBitwarden({ fileContent, fileType })
      setResult({ passwords: count })
    } catch (error) {
      setError(error instanceof Error ? error.message : 'Could not read Bitwarden export file.')
    } finally {
      setImporting(false)
    }
  }

  const close = () => {
    if (!importing) {
      onClose()
    }
  }
  const canImportBitwardenCLI = bwStatus?.installed && (bwStatus.status === 'unlocked' || (bwStatus.status === 'locked' && masterPassword.length > 0))
  return <Modal open onClose={close} title="Import from your browser" chromeless className="rounded-[22px]!">
    <section className="bg-surface p-6">
      <h2 className="pr-7 text-[22px] font-semibold tracking-tight text-ink">Import from your browser</h2>
      <p className="mt-2 text-[13px] text-ink-2">Choose data to bring over to the built-in browser.</p>
      <label className="mt-6 flex items-center gap-4 text-[13px] text-ink-2">
        From
        <select aria-label="Browser profile" value={profileId} disabled={loading || importing}
          onChange={(event) => {
            setProfileId(event.target.value)
            setError('')
            setResult(undefined)
          }}
          className="h-10 min-w-0 flex-1 rounded-xl border border-border bg-surface-2 px-3 text-[14px] text-ink outline-none focus:border-primary disabled:opacity-50">
          {loading ? <option value="">Reading browser profiles…</option> : null}
          {profiles.map((profile) => <option key={profile.id} value={profile.id}>{profile.browser} · {profile.name}</option>)}
          {!loading ? <option value={BITWARDEN_ID}>Bitwarden · Vault logins</option> : null}
        </select>
      </label>
      {isBitwarden ? (
        <div className="mt-4 space-y-3 rounded-2xl border border-border bg-bg/40 p-4">
          <div className="flex items-center gap-3">
            <KeyRound size={20} className="shrink-0 text-ink-2" />
            <div className="min-w-0 flex-1">
              <p className="text-[14px] text-ink">Bitwarden vault logins</p>
              <p className="text-[12px] text-ink-2">
                {bwStatus?.installed
                  ? bwStatus.status === 'unlocked'
                    ? `Bitwarden CLI unlocked${bwStatus.email ? ` (${bwStatus.email})` : ''}.`
                    : bwStatus.status === 'locked'
                      ? `Vault locked${bwStatus.email ? ` (${bwStatus.email})` : ''}. Enter your master password to sync.`
                      : 'Sign in with `bw login` in Terminal or import a vault export below.'
                  : 'Import a Bitwarden .json or .csv export, or install Bitwarden CLI (`bw`).'}
              </p>
            </div>
          </div>
          {bwStatus?.installed && bwStatus.status === 'locked' ? (
            <Input
              type="password"
              aria-label="Bitwarden master password"
              placeholder="Bitwarden master password"
              value={masterPassword}
              disabled={importing}
              onChange={(event) => setMasterPassword(event.target.value)}
            />
          ) : null}
          <input
            ref={fileInputRef}
            type="file"
            accept=".json,.csv"
            className="hidden"
            onChange={(event) => {
              const file = event.target.files?.[0]
              event.target.value = ''
              if (file) void handleBitwardenFile(file)
            }}
          />
          <Button
            className="w-full justify-center rounded-xl! bg-surface-2"
            disabled={importing}
            onClick={() => fileInputRef.current?.click()}
          >
            <Upload size={14} />
            Import Bitwarden export (.json / .csv)
          </Button>
        </div>
      ) : (
        <>
          {profile ? <p className="mt-3 text-[13px] text-ink-2">Close {profile.browser} completely before importing.</p> : null}
          <div className="mt-5 divide-y divide-border rounded-2xl border border-border bg-bg/40 px-4">
            <div className="flex min-h-14 items-center gap-3">
              <KeyRound size={20} className="shrink-0 text-ink-2" />
              <span className="flex-1 text-[14px] text-ink">Saved passwords</span>
              <Switch className="before:absolute before:-inset-2.5" aria-label="Import saved passwords" checked={selection.passwords} disabled={importing || !profile?.passwords || Boolean(complete)} onChange={setPasswords} />
            </div>
            <div className="flex min-h-14 items-center gap-3">
              <Cookie size={20} className="shrink-0 text-ink-2" />
              <span className="flex-1 text-[14px] text-ink">Cookies</span>
              <Switch className="before:absolute before:-inset-2.5" aria-label="Import cookies" checked={selection.cookies} disabled={importing || !profile?.cookies || Boolean(complete)} onChange={setCookies} />
            </div>
          </div>
          <p className="mt-3 text-[12px] leading-relaxed text-ink-2">
            {profile?.passwords ? 'Imports HTTPS logins. Existing Design Insaeit Agent passwords are kept.' : 'Password import is available from Chrome, Edge, Arc, and Ardia on macOS.'}
          </p>
          {profile ? <p className="mt-3 text-[12px] text-ink-2">Import may ask to unlock {profile.browser}’s saved data.</p> : null}
          {!loading && !profiles.length && !error ? <p className="mt-3 text-[13px] text-ink-2">Use Chrome, Edge, Arc, or Ardia on macOS, Firefox for cookies, or Bitwarden above.</p> : null}
        </>
      )}
      {result ? <div role="status" className="mt-4 space-y-1 text-[13px] text-ink">
        {(['passwords', 'cookies'] as const).map((kind) => {
          const count = result[kind]
          if (!count) {
            return null
          }
          return <p key={kind}>
            {count.error || `Imported ${count.imported} ${count.imported === 1 ? kind.slice(0, -1) : kind}.`}
            {count.skipped ? ` Kept ${count.skipped} existing or duplicate logins.` : ''}
            {count.failed ? ` ${count.failed} could not be imported.` : ''}
          </p>
        })}
      </div> : null}
      {error ? <p role="alert" className="mt-3 text-[13px] text-danger">{error}</p> : null}
      <div className="mt-6 flex justify-end gap-3">
        <Button className="min-h-10 rounded-xl! bg-surface-2 px-4" disabled={importing} onClick={onClose}>{result ? 'Done' : 'Cancel'}</Button>
        {!complete && (!isBitwarden || canImportBitwardenCLI) ? <Button variant="primary" className="min-h-10 rounded-xl! bg-ink! px-4 text-bg! hover:bg-ink/90!" disabled={importing || loading || (!isBitwarden && !selection.cookies && !selection.passwords)} onClick={() => void startImport()}>
          {importing ? <LoaderCircle size={14} className="animate-spin" /> : null}
          {importing ? 'Importing…' : 'Import'}
        </Button> : null}
      </div>
    </section>
  </Modal>
}
