import { render, screen } from "@testing-library/react";
import { App } from "./App";

describe("App", () => {
  it("renders the application shell", () => {
    render(<App />);

    expect(
      screen.getByRole("heading", { name: "Mithril" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText("The application foundation is ready."),
    ).toBeInTheDocument();
  });
});
