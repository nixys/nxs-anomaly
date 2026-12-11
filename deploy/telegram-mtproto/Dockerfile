FROM python:3.12-slim
WORKDIR /app
COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt
COPY adapter.py mtproxy_transport.py ./
RUN --mount=type=bind,source=test_adapter.py,target=/app/test_adapter.py python -B -m unittest -v test_adapter
USER 10001:10001
ENV PYTHONDONTWRITEBYTECODE=1
CMD ["python", "/app/adapter.py"]
