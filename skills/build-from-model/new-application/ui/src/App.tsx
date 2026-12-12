import { useState, type ReactNode } from 'react'

interface Screen {
  id: string
  label: string
  render: () => ReactNode
}

/**
 * One entry per screen a slice's `ui` declares in the model, in the order the model shows them.
 * No router: a tab switch says exactly what the model says without adding a dependency it does not
 * ask for. Revisit when the screen count makes it awkward.
 *
 * Each screen lives in `src/features/<feature>/`, with its own `api.ts` calling `api` from
 * `src/api/client.ts`. Example:
 *
 *   { id: 'orders', label: 'Orders', render: () => <OrdersPage /> },
 */
const SCREENS: Screen[] = []

export function App() {
  const [active, setActive] = useState<string | undefined>(SCREENS[0]?.id)

  if (SCREENS.length === 0) {
    return (
      <main className="page">
        <h1>No screens yet</h1>
        <p className="muted">Screens appear here as the model&apos;s slices are built.</p>
      </main>
    )
  }

  return (
    <>
      <nav className="slice-nav" aria-label="Screens">
        {SCREENS.map((screen) => (
          <button
            key={screen.id}
            type="button"
            className={screen.id === active ? 'slice-tab is-active' : 'slice-tab'}
            aria-current={screen.id === active ? 'page' : undefined}
            onClick={() => setActive(screen.id)}
          >
            {screen.label}
          </button>
        ))}
      </nav>
      {SCREENS.find((screen) => screen.id === active)?.render()}
    </>
  )
}
