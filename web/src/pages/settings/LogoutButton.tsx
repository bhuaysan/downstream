import { Button } from '../../components/ui/Button'
import { useLogout } from './useLogout'

export function LogoutButton({ className }: { className?: string }) {
  const logout = useLogout()
  return (
    <Button
      variant="ghost"
      size="sm"
      className={className}
      loading={logout.isPending}
      onClick={() => {
        logout.mutate()
      }}
    >
      Log out
    </Button>
  )
}
