import { FoundryClient, FoundryAPIError } from "../src/client";

// Mock global fetch
const mockFetch = jest.fn();
global.fetch = mockFetch as unknown as typeof fetch;

describe("FoundryClient", () => {
  let client: FoundryClient;

  beforeEach(() => {
    client = new FoundryClient("http://localhost:8080", { apiKey: "test-key" });
    mockFetch.mockReset();
  });

  it("creates workflow", async () => {
    const mockWorkflow = {
      id: "wf-1",
      name: "test",
      version: "1.0",
      description: "",
      steps: [],
      cost_budget: 0,
      created_at: "",
      updated_at: "",
    };
    mockFetch.mockResolvedValueOnce({
      status: 201,
      headers: new Headers({ "content-length": "100" }),
      json: async () => mockWorkflow,
    });

    const wf = await client.createWorkflow("name: test\nversion: '1.0'");
    expect(wf.id).toBe("wf-1");
    expect(mockFetch).toHaveBeenCalledWith(
      "http://localhost:8080/api/v1/workflows",
      expect.objectContaining({ method: "POST" }),
    );
  });

  it("throws FoundryAPIError on 4xx", async () => {
    mockFetch.mockResolvedValueOnce({
      status: 404,
      headers: new Headers(),
      text: async () => JSON.stringify({ error: "not found", code: "Not Found" }),
    });

    await expect(client.getWorkflow("missing-id")).rejects.toThrow(
      FoundryAPIError,
    );
  });

  it("includes auth header when API key is set", async () => {
    mockFetch.mockResolvedValueOnce({
      status: 200,
      headers: new Headers({ "content-length": "2" }),
      json: async () => ({ status: "ok" }),
    });

    await client.health();
    const call = mockFetch.mock.calls[0];
    expect(call[1].headers.Authorization).toBe("Bearer test-key");
  });

  it("lists workflows with pagination", async () => {
    mockFetch.mockResolvedValueOnce({
      status: 200,
      headers: new Headers({ "content-length": "2" }),
      json: async () => [],
    });

    await client.listWorkflows(10, 5);
    expect(mockFetch).toHaveBeenCalledWith(
      "http://localhost:8080/api/v1/workflows?limit=10&offset=5",
      expect.anything(),
    );
  });
});
