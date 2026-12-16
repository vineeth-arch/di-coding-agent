import { type ReactNode, useState } from 'react'
import { DesignInsaeitLogo } from '@/components/home/DesignInsaeitLogo'
import { PixelWordmark } from '@/components/home/PixelWordmark'
import { SceneryArt } from '@/components/home/scenery/SceneryArt'
import { useAppearance } from '@/lib/appearance'
import { DEFAULT_HOME_WORDMARK, effectiveHomeWordmark, isHomeLogoUrl, normalizeHomeWordmark } from '@/lib/homeWordmark'

function LogoImage({ url }: { url: string }) {
  const { settings } = useAppearance()
  const [failed, setFailed] = useState(false)
  if (failed) return <DesignInsaeitLogo showAgenticOS />
  return (
    <img
      src={url}
      alt="Home logo"
      referrerPolicy="no-referrer"
      onError={() => setFailed(true)}
      className={`block max-h-full max-w-full object-contain ${settings.invertHomeLogoInLightMode ? 'invert' : ''} ${settings.invertHomeLogoInDarkMode ? 'dark:invert' : 'dark:invert-0'}`}
    />
  )
}

function HomeLogo() {
  const { settings } = useAppearance()
  const custom = normalizeHomeWordmark(settings.homeWordmark)
  if (!custom) return <DesignInsaeitLogo showAgenticOS />
  const wordmark = effectiveHomeWordmark(settings.homeWordmark)
  return isHomeLogoUrl(wordmark) ? <LogoImage key={wordmark} url={wordmark} /> : <PixelWordmark text={wordmark || DEFAULT_HOME_WORDMARK} />
}

export function HomeStage({ children }: { children: ReactNode }) {
  return (
    <div className="relative isolate flex h-full items-center justify-center overflow-hidden px-10 max-sm:px-4 [container-type:size]">
      <SceneryArt />
      <div className="flex w-full max-w-[640px] flex-col gap-[min(3.5cqh,32px)]">
        <div className="flex h-[clamp(64px,28cqh-48px,192px)] items-center justify-center">
          <HomeLogo />
        </div>
        {children}
      </div>
    </div>
  )
}
