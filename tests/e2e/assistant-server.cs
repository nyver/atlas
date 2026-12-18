using System;
using System.IO;
using System.Net;
using System.Net.Sockets;
using System.Text;
using System.Threading;

public sealed class AtlasAssistantServer : IDisposable
{
    public const string CopyTable = "| Вход | Результат |\n| :--- | ---: |\n| Учёт | Запись |";
    public const string CopyMermaid = "```mermaid\nflowchart LR\n  A[Учет] --> B[Брокер]\n```";
    public const string CopyPlantUML = "```puml\nAlice -> Bob: Пример\n```";
    public const string CopyAnswer = "Таблица и диаграммы. [S1]\n\n" + CopyTable + "\n\n" + CopyMermaid + "\n\n" + CopyPlantUML;
    private static readonly Encoding Utf8 = new UTF8Encoding(false);
    private readonly TcpListener listener = new TcpListener(IPAddress.Loopback, 0);
    private readonly Thread worker;
    private int requests, stopped;

    public AtlasAssistantServer()
    {
        listener.Start();
        worker = new Thread(Run) { IsBackground = true };
        worker.Start();
    }

    public int Port { get { return ((IPEndPoint)listener.LocalEndpoint).Port; } }
    public int Requests { get { return Volatile.Read(ref requests); } }
    public int Stopped { get { return Volatile.Read(ref stopped); } }
    public string LastQuestion { get; private set; }

    private static string Line(Stream stream)
    {
        using (var buffer = new MemoryStream())
        {
            for (int c; (c = stream.ReadByte()) != -1 && c != '\n'; )
            {
                if (buffer.Length >= 8192) throw new IOException("Header limit");
                if (c != '\r') buffer.WriteByte((byte)c);
            }
            return Utf8.GetString(buffer.ToArray());
        }
    }

    private static void Write(Stream stream, string value)
    {
        var buffer = Utf8.GetBytes(value);
        stream.Write(buffer, 0, buffer.Length);
    }

    private void Run()
    {
        for (;;)
        {
            TcpClient client;
            try { client = listener.AcceptTcpClient(); }
            catch (SocketException) { return; }
            catch (ObjectDisposedException) { return; }
            using (client)
            {
                client.ReceiveTimeout = 8000;
                client.SendTimeout = 2000;
                try { Respond(client.GetStream()); }
                catch (IOException) { }
            }
        }
    }

    private void Respond(Stream stream)
    {
        var request = Line(stream);
        if (request.Length == 0) return;
        var bytes = 0;
        for (var header = Line(stream); header.Length != 0; header = Line(stream))
        {
            if (header.StartsWith("Content-Length:", StringComparison.OrdinalIgnoreCase))
                int.TryParse(header.Substring(15).Trim(), out bytes);
        }
        if (bytes < 0 || bytes > 262144) return;
        var body = new byte[bytes];
        for (var at = 0; at < bytes;)
        {
            var count = stream.Read(body, at, bytes - at);
            if (count == 0) return;
            at += count;
        }
        LastQuestion = Utf8.GetString(body);
        Interlocked.Increment(ref requests);
        if (request.StartsWith("GET /v1/models "))
        {
            Write(stream, "HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Type: application/json\r\n\r\n{\"data\":[{\"id\":\"training-model\"}]}");
        }
        else if (LastQuestion.Contains("Вопрос: Какое окно запрашивает Alerting?"))
        {
            Write(stream, "HTTP/1.1 429 Too Many Requests\r\nRetry-After: 17\r\nConnection: close\r\nContent-Length: 0\r\n\r\n");
        }
        else
        {
            Write(stream, "HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Type: text/event-stream\r\n\r\n");
            if (LastQuestion.Contains("Вопрос: Где вычисляются экземпляры?"))
            {
                Write(stream, "data: {\"choices\":[\r\n");
                Write(stream, "data: {\"delta\":{\"content\":\"Сервис pfin-events [S1]. [S99]\"}}]}\r\n\r\ndata: [DONE]\n\n");
            }
            else if (LastQuestion.Contains("Вопрос: event_id таблица и диаграммы"))
            {
                Write(stream, "data: {\"choices\":[{\"delta\":{\"content\":\"" + CopyAnswer.Replace("\n", "\\n") + "\"}}]}\n\ndata: [DONE]\n\n");
            }
            else if (LastQuestion.Contains("Вопрос: event_id"))
            {
                Write(stream, "data: {\"choices\":[{\"delta\":{\"content\":\"Часть без ссылки.\"}}]}\n\ndata: {\"error\":{\"message\":\"synthetic\"}}\n\n");
            }
            else
            {
                Write(stream, "data: {\"choices\":[{\"delta\":{\"content\":\"Начало ответа.\"}}]}\n\n");
                if (stream.ReadByte() == -1) Interlocked.Increment(ref stopped);
            }
        }
    }

    public void Dispose()
    {
        listener.Stop();
        worker.Join(9000);
    }
}
