import { useNavigate } from '@tanstack/react-router'
import { useEffect, useRef, useState } from 'react'

import { useIndexers, useServers } from '../api/queries'
import { useConnection } from '../api/useConnection'
import { Skeleton } from '../components/ui/Skeleton'
import { DoneStep } from './onboarding/DoneStep'
import { IndexerStep } from './onboarding/IndexerStep'
import { Steps, type StepId } from './onboarding/parts'
import { ServerStep } from './onboarding/ServerStep'
import { rememberSetup } from './onboarding/skip'
import { SoloLayout } from './onboarding/SoloLayout'
import { WelcomeStep } from './onboarding/WelcomeStep'

// First-run setup at /welcome, without the app chrome. Opened with a server
// already saved, it starts at the first step that is still missing.
export function OnboardingPage() {
  const { data: servers } = useServers()
  const { data: indexers } = useIndexers()

  if (servers === undefined || indexers === undefined) {
    return (
      <SoloLayout sideLabel="Setup steps" side={<Steps current="welcome" />}>
        <div aria-busy="true" aria-label="Loading" className="flex flex-col gap-3">
          <Skeleton className="h-8 w-2/3" />
          <Skeleton className="h-5 w-full" />
        </div>
      </SoloLayout>
    )
  }
  return (
    <Flow
      start={servers.length === 0 ? 'welcome' : indexers.length === 0 ? 'indexer' : 'done'}
    />
  )
}

// The start step is read once: saving a server changes the lists before
// the step moves on.
function Flow({ start }: { start: StepId }) {
  const [step, setStep] = useState(start)
  return (
    <SoloLayout sideLabel="Setup steps" side={<Steps current={step} />}>
      <StepView step={step} setStep={setStep} />
    </SoloLayout>
  )
}

function StepView({ step, setStep }: { step: StepId; setStep: (s: StepId) => void }) {
  const navigate = useNavigate()
  const offline = useConnection() === 'offline'

  // After a step change the heading takes focus, so the next Tab starts at
  // the new step's first field and a screen reader reads where it is.
  const shown = useRef(step)
  useEffect(() => {
    if (shown.current === step) {
      return
    }
    shown.current = step
    document.querySelector<HTMLElement>('#main h1')?.focus()
  }, [step])

  switch (step) {
    case 'welcome':
      return (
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
      )
    case 'server':
      return (
        <ServerStep
          offline={offline}
          onBack={() => {
            setStep('welcome')
          }}
          onNext={() => {
            setStep('indexer')
          }}
        />
      )
    case 'indexer':
      return (
        <IndexerStep
          offline={offline}
          onBack={() => {
            setStep('server')
          }}
          onNext={() => {
            setStep('done')
          }}
          onSkip={() => {
            setStep('done')
          }}
        />
      )
    case 'done':
      return <DoneStep />
  }
}
