import { useNavigate } from '@tanstack/react-router'
import { useEffect, useRef, useState } from 'react'

import { useAuthInfo, useIndexers, useServers } from '../api/queries'
import { useConnection } from '../api/useConnection'
import { Skeleton } from '../components/ui/Skeleton'
import { DoneStep } from './onboarding/DoneStep'
import { IndexerStep } from './onboarding/IndexerStep'
import { LoginStep } from './onboarding/LoginStep'
import { Steps, type StepId } from './onboarding/parts'
import { ServerStep } from './onboarding/ServerStep'
import { rememberSetup } from './onboarding/skip'
import { SoloLayout } from './onboarding/SoloLayout'
import { WelcomeStep } from './onboarding/WelcomeStep'

function Loading() {
  return (
    <SoloLayout>
      <div aria-busy="true" aria-label="Loading" className="flex flex-col gap-3">
        <Skeleton className="h-8 w-2/3" />
        <Skeleton className="h-5 w-full" />
      </div>
    </SoloLayout>
  )
}

// First-run setup at /welcome, without the app chrome. Opened with a server
// already saved, it starts at the first step that is still missing. On a
// fresh install (login mode "setup") nobody is logged in yet, so nothing is
// read from the daemon and the Login step comes after the welcome.
export function OnboardingPage() {
  const info = useAuthInfo()
  // Read once: saving the login turns the mode into "password" or "off", and
  // the flow must not start over for that.
  const [fresh, setFresh] = useState<boolean | null>(null)
  if (fresh === null && info.data !== undefined) {
    setFresh(info.data.mode === 'setup')
  }
  if (fresh === null) {
    return <Loading />
  }
  return fresh ? <Flow start="welcome" fresh /> : <Started />
}

function Started() {
  const { data: servers } = useServers()
  const { data: indexers } = useIndexers()
  if (servers === undefined || indexers === undefined) {
    return <Loading />
  }
  return (
    <Flow start={servers.length === 0 ? 'welcome' : indexers.length === 0 ? 'indexer' : 'done'} />
  )
}

// The start step and `fresh` are read once: saving the login or a server
// changes what the daemon reports before the step moves on.
function Flow({ start, fresh = false }: { start: StepId; fresh?: boolean }) {
  const [step, setStep] = useState(start)
  const [loginDone, setLoginDone] = useState(false)
  const [withLogin] = useState(fresh)
  return (
    <SoloLayout sideLabel="Setup steps" side={<Steps current={step} withLogin={withLogin} />}>
      <StepView
        step={step}
        setStep={setStep}
        askLogin={withLogin && !loginDone}
        onLoginDone={() => {
          setLoginDone(true)
        }}
      />
    </SoloLayout>
  )
}

interface ViewProps {
  step: StepId
  setStep: (s: StepId) => void
  /** The Login step is next and has not been done yet. */
  askLogin: boolean
  onLoginDone: () => void
}

function StepView({ step, setStep, askLogin, onLoginDone }: ViewProps) {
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
            setStep(askLogin ? 'login' : 'server')
          }}
          onSkip={
            askLogin
              ? undefined
              : () => {
                  rememberSetup('skipped')
                  void navigate({ to: '/queue' })
                }
          }
        />
      )
    case 'login':
      return (
        <LoginStep
          offline={offline}
          onBack={() => {
            setStep('welcome')
          }}
          onNext={() => {
            onLoginDone()
            setStep('server')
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
        />
      )
    case 'done':
      return <DoneStep />
  }
}
