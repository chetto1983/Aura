// The page's bottom edge. It keeps every page above the phone's own buttons and keyboard.
export function BottomDock() {
  return (
    <div className="shell-bottom-dock grid min-h-0 bg-surface pb-[max(env(safe-area-inset-bottom),0px)] [padding-bottom:calc(max(env(safe-area-inset-bottom),0px)+env(keyboard-inset-height,0px))]" />
  );
}
