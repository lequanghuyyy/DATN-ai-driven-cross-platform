import { createContext, useContext, type ReactNode } from 'react';

const PortalVisibilityContext = createContext(true);

export function PortalVisibilityProvider({ active, children }: { active: boolean; children: ReactNode }) {
  const parentActive = useContext(PortalVisibilityContext);
  return <PortalVisibilityContext.Provider value={active && parentActive}>{children}</PortalVisibilityContext.Provider>;
}

export function usePortalVisibility(): boolean {
  return useContext(PortalVisibilityContext);
}
