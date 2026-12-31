import { useNavigate, useParams } from 'react-router';
import { BrowserLiveView } from '../browserLive/BrowserLiveView';

/** The live view on a page of its own, for another channel's user or a second screen. */
export function BrowserLivePage() {
  const { session = '' } = useParams();
  const navigate = useNavigate();
  return (
    <main className="h-dvh">
      <BrowserLiveView
        key={session}
        session={session}
        onClose={() => {
          window.close();
          // A browser closes only a window that a page opened: one opened from a link elsewhere
          // goes to the chat.
          if (!window.closed) void navigate('/');
        }}
      />
    </main>
  );
}
