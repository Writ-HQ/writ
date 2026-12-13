import { AppNotFound } from "@/components/not-found/app-not-found";

// What notFound() shows in the signed-in app (about 90 pages call it for a
// record that is gone or in another workspace), and what an app address
// that matches no page shows ([...rest]/page.tsx): inside the app's shell.
export default function NotFound() {
  return <AppNotFound />;
}
