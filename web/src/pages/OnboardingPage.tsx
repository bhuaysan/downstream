import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'

import { useIndexers, useServers } from '../api/queries'
import { useConnection } from '../api/useConnection'
import { ThemeToggle } from '../components/ThemeToggle'
import { Skeleton } from '../components/ui/Skeleton'
import { DoneStep } from './onboarding/DoneStep'
import { IndexerStep } from './onboarding/IndexerStep'
import { Progress, type StepId } from './onboarding/parts'
import { ServerStep } from './onboarding/ServerStep'
import { rememberSetup } from './onboarding/skip'
import { WelcomeStep } from './onboarding/WelcomeStep'

// First-run setup at /welcome, without the app chrome. Opened with a server
// already saved, it starts at the first step that is still missing.
export function OnboardingPage() {
  const { data: servers } = useServers()
  const { data: indexers } = useIndexers()
  const ready = servers !== undefined && indexers !== undefined

  return (
    <div className="min-h-dvh bg-bg text-fg">
      <div className="mx-auto flex w-full max-w-[36rem] flex-col gap-8 px-5 py-8 md:py-14">
        <header className="flex items-center justify-between">
          <div className="font-mono text-[15px] font-medium">
            <span className="text-accent">~/</span>downstream
          </div>
          <ThemeToggle />
        </header>
        {ready ? (
          <Flow
            start={servers.length === 0 ? 'welcome' : indexers.length === 0 ? 'indexer' : 'done'}
          />
        ) : (
          <div aria-busy="true" aria-label="Loading" className="flex flex-col gap-3">
            <Skeleton className="h-6 w-2/3" />
            <Skeleton className="h-4 w-full" />
          </div>
        )}
      </div>
    </div>
  )
}

function Flow({ start }: { start: StepId }) {
  const navigate = useNavigate()
  const offline = useConnection() === 'offline'
  const [step, setStep] = useState(start)

  return (
    <>
      {step !== 'welcome' && <Progress current={step} />}
      {step === 'welcome' && (
        <WelcomeStep
          onStart={() => {
            rememberSetup('offered')
            setStep('server')
          }}
          onSkip={() => {
            rememberSetup('skipped')
            void navigate({ to: '/queue' })
          }}
        />
      )}
      {step === 'server' && (
        <ServerStep
          offline={offline}
          onBack={() => {
            setStep('welcome')
          }}
          onNext={() => {
            setStep('indexer')
          }}
        />
      )}
      {step === 'indexer' && (
        <IndexerStep
          offline={offline}
          onBack={() => {
            setStep('server')
          }}
          onNext={() => {
            setStep('done')
          }}
        />
      )}
      {step === 'done' && <DoneStep />}
    </>
  )
}
