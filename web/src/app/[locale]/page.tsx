import { BuiltFor } from "@/components/landing/built-for";
import { Footer } from "@/components/landing/footer";
import { AnnouncementBar, Navbar } from "@/components/landing/header";
import { Hero } from "@/components/landing/hero";
import { ScrollToTop } from "@/components/landing/scroll-to-top";
import { Closing, Faq, Features, Overview, Security, Stats } from "@/components/landing/sections";

// The public landing page. Every call to action is a button that is not
// wired to anything yet.
export default function LandingPage() {
  return (
    <>
      <ScrollToTop />
      <AnnouncementBar />
      <Navbar />
      <main>
        <Hero />
        <Stats />
        <Overview />
        <Features />
        <BuiltFor />
        <Security />
        <Faq />
        <Closing />
      </main>
      <Footer />
    </>
  );
}
