import { BuiltFor } from "@/components/landing/built-for";
import { Compare } from "@/components/landing/compare";
import { Footer } from "@/components/landing/footer";
import { AnnouncementBar, Navbar } from "@/components/landing/header";
import { Hero } from "@/components/landing/hero";
import { Integrations } from "@/components/landing/integrations";
import { ScrollToTop } from "@/components/landing/scroll-to-top";
import { Closing, Faq, Overview, Security, Stats } from "@/components/landing/sections";
import { Walkthrough } from "@/components/landing/walkthrough";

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
        <Walkthrough />
        <BuiltFor />
        <Compare />
        <Integrations />
        <Security />
        <Faq />
        <Closing />
      </main>
      <Footer />
    </>
  );
}
